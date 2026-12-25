package coding

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
)

func TestWorkIn(t *testing.T) {
	minutes := func(pairs ...int64) (spans []span) {
		for i := 0; i < len(pairs); i += 2 {
			spans = append(spans, span{pairs[i] * time.Minute.Microseconds(), pairs[i+1] * time.Minute.Microseconds()})
		}
		return spans
	}
	for name, tc := range map[string]struct{ requests, steps, want []span }{
		"short pauses count":                {minutes(0, 9), minutes(1, 2, 5, 9), minutes(0, 9)},
		"a long pause counts 5 minutes":     {minutes(0, 120), minutes(1, 2, 119, 120), minutes(0, 7, 119, 120)},
		"a wait at the end":                 {minutes(0, 600), minutes(1, 2), minutes(0, 7)},
		"no step at all":                    {minutes(0, 600), nil, minutes(0, 5)},
		"between requests nothing counts":   {minutes(0, 2, 4, 6), minutes(0, 2, 4, 6), minutes(0, 2, 4, 6)},
		"requests that overlap":             {minutes(0, 4, 2, 6), minutes(0, 4, 2, 6), minutes(0, 6)},
		"a step from before the request":    {minutes(10, 20), minutes(6, 11, 19, 20), minutes(10, 16, 19, 20)},
		"steps at the same time count once": {minutes(0, 5), minutes(0, 5, 1, 3, 2, 4), minutes(0, 5)},
	} {
		assert.Equal(t, tc.want, workIn(tc.requests, tc.steps), name)
	}
}

// The agent asks something in the evening, and the user answers in the morning. A command waits
// for a yes too, and a subagent goes on while the main agent waits.
func TestLength_WithoutTheWaits(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	start := time.Now().UTC().Truncate(time.Hour).AddDate(0, 0, -3)
	h := newHistory("/home/dev/shop", start).prompt("x").answer(1)
	asked := h.at
	h.tool("AskUserQuestion", "", "").at = asked.Add(9 * time.Hour)
	h.Steps[len(h.Steps)-1].End = h.at
	h.command(sh("make deploy", "", agentlog.OK), agentlog.OK, 2*time.Hour).answer(1)
	store(t, db, mainFile("s1"), &h.Batch)

	page, err := db.Sessions(ctx, &SessionQuery{Limit: 10})
	require.NoError(t, err)
	length := page.Sessions[0].Length
	// 5 minutes for the question, 10 for the command, and seconds for the rest.
	assert.InDelta(t, (asked.Sub(start) + 15*time.Minute).Minutes(), length.Minutes(), 1)

	activity, err := db.Activity(ctx, &Filter{})
	require.NoError(t, err)
	var active time.Duration
	for _, s := range activity.Spans {
		active += s.To.Sub(s.From)
	}
	assert.Equal(t, length, active)
	detail, err := db.Session(ctx, page.Sessions[0].ID)
	require.NoError(t, err)
	assert.Equal(t, length, detail.Requests[0].Length)
}

// The migration does in SQL what workIn does, for requests that overlap, long pauses and steps without an end.
func TestWork_AsInTheMigration(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	const sessions = 40
	for i := range sessions {
		store(t, db, mainFile(fmt.Sprint("s", i)), &newHistory("/home/dev/shop", start.Add(time.Duration(i)*time.Second)).prompt("x").answer(1).Batch)
	}
	random := rand.New(rand.NewPCG(1, 2))
	require.NoError(t, db.file.WithSQLTx(ctx, func(tx *sql.Tx) error {
		for i := range sessions {
			var source, message, at int64
			if err := tx.QueryRow(`SELECT source, message, started_at FROM steps WHERE source IN (SELECT id FROM sources WHERE session = ?)`, i+1).
				Scan(&source, &message, &at); err != nil {
				return err
			}
			some := func(most time.Duration) int64 { return random.Int64N(most.Microseconds()/int64(1+i%4)) / 1e6 * 1e6 }
			for n := range int64(2 + i%12) {
				from := at + some(4*time.Hour)
				if _, err := tx.Exec(`INSERT INTO requests (source, number, record_id, typed, message, started_at, ended_at) VALUES (?, ?, ?, 1, ?, ?, ?)`,
					source, n+10, fmt.Sprint(source, "-", n), message, from, from+some(time.Hour)); err != nil {
					return err
				}
			}
			for n := range int64(i) {
				from := at + some(5*time.Hour)
				var to *int64
				if n%5 > 0 {
					to = ptr(from + some(12*time.Minute))
				}
				if _, err := tx.Exec(`INSERT INTO steps (source, seq, request, source_id, kind, name, message, started_at, ended_at, mark, is_command,
						input_tokens, cache_write_tokens, cache_read_tokens, output_tokens) VALUES (?, ?, 1, ?, 'TOOL', ?, ?, ?, ?, 'ok', 0, 0, 0, 0, 0)`,
					source, n+10, fmt.Sprint("call-", n), []string{"Read", "AskUserQuestion", "Bash"}[n%3], message, from, to); err != nil {
					return err
				}
			}
			if err := (&Update{ctx: ctx, q: db.writeQ.WithTx(tx)}).totals(int64(i + 1)); err != nil {
				return err
			}
		}
		return nil
	}))
	assert.Greater(t, len(quarterRows(t, db, "work")), 2*sessions)
	assertActivity(t, db)
}

// A period can begin and end inside a quarter of an hour. Its parts add up to all.
func TestActivity_PartsOfAQuarter(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	h := newHistory("/home/dev/shop", start).prompt("Fix")
	for range 30 {
		h.answerOf(opus, agentlog.Tokens{Input: 100, CacheWrite: 19_900, CacheRead: 190_000, Output: 500}).after(2 * time.Minute)
	}
	store(t, db, mainFile("a"), &h.Batch)
	child := newHistory("/home/dev/shop", start.Add(4*time.Minute)).answerOf(opus, agentlog.Tokens{Input: 1000, Output: 10})
	store(t, db, subagentFile("a"), &child.Batch)

	whole, spent, tokens := spendingIn(t, db, &Filter{})
	all, err := db.Activity(ctx, &Filter{})
	require.NoError(t, err)
	worked := func(activity *Activity) (us int64) {
		for _, s := range activity.Spans {
			us += s.To.Sub(s.From).Microseconds()
		}
		return us
	}
	for _, cut := range [][]time.Duration{{7 * time.Minute}, {15 * time.Minute}, {3 * time.Minute, 5 * time.Minute}, {14 * time.Minute, 46 * time.Minute}} {
		var parts Spending
		var partsSpent Spent
		var partsTokens agentlog.Tokens
		var partsWorked int64
		for i := range len(cut) + 1 {
			filter := &Filter{}
			if i > 0 {
				filter.From = start.Add(cut[i-1])
			}
			if i < len(cut) {
				filter.To = start.Add(cut[i])
			}
			part, partSpent, partTokens := spendingIn(t, db, filter)
			parts, partsSpent, partsTokens = parts.Add(&part), partsSpent.Add(partSpent), partsTokens.Add(partTokens)
			activity, err := db.Activity(ctx, filter)
			require.NoError(t, err)
			assert.NotZero(t, part.All().Tokens, "%v %d", cut, i)
			partsWorked += worked(activity)
		}
		assert.Equal(t, whole, parts, cut)
		assert.Equal(t, spent, partsSpent, cut)
		assert.Equal(t, tokens, partsTokens, cut)
		assert.Equal(t, worked(all), partsWorked, cut)
	}
}
