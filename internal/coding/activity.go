package coding

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/aryanvijaywargia/crossrig/db/gen/go/codingsqlite"
)

// Activity is what the picked sessions did in the period of a filter.
type Activity struct {
	// Sessions are those that the filter picks, without their models and facts.
	Sessions []*Session
	// Slots has what they did in each quarter of an hour. Of a quarter in which the period starts or
	// ends it has only the part in the period.
	Slots []Quarter
	Spans []Span
	// For says what the tokens of all slots were for.
	For Spending
}

// Span is a time in which the main agent of a session worked on a request, as Session.Length
// counts it. It is cut at the ends of the period.
type Span struct {
	Session  *Session
	From, To time.Time
}

// Activity reads what the sessions that the filter picks did in its period. Like Quarters it reads
// small tables, and steps only for a quarter that is not all in the period.
func (db *DB) Activity(ctx context.Context, filter *Filter) (*Activity, error) {
	all, err := db.allSessions(ctx)
	if err != nil {
		return nil, err
	}
	picked, err := db.pick(ctx, all, filter)
	if err != nil {
		return nil, err
	}
	activity := &Activity{}
	for i := range all {
		if s := &all[i]; picked[s.row.ID] != nil {
			activity.Sessions = append(activity.Sessions, s)
		}
	}
	since, before := filter.quarters()
	rows, err := db.q.ListActivity(ctx, codingsqlite.ListActivityParams{Since: since, Before: before})
	if err != nil {
		return nil, fmt.Errorf("read what the sessions did: %w", err)
	}
	cut := filter.cutQuarters()
	inCut := map[int64][]int64{} // The sessions of each quarter that is cut.
	for i := range rows {
		row := &rows[i]
		s := picked[row.Session]
		switch {
		case s == nil:
		case slices.Contains(cut, row.Quarter):
			if ids := inCut[row.Quarter]; !slices.Contains(ids, row.Session) {
				inCut[row.Quarter] = append(ids, row.Session)
			}
		default:
			activity.Slots = append(activity.Slots, quarterOf(s, row))
		}
	}
	spending, err := db.q.ListSpending(ctx, codingsqlite.ListSpendingParams{Since: since, Before: before})
	if err != nil {
		return nil, fmt.Errorf("read what the tokens were for: %w", err)
	}
	for i := range spending {
		if row := &spending[i]; picked[row.Session] != nil && !slices.Contains(cut, row.Quarter) {
			activity.For = activity.For.Add(partsOf(row))
		}
	}
	for quarter, sessions := range inCut {
		if err := db.addCut(ctx, activity, filter, quarter, sessions, picked); err != nil {
			return nil, err
		}
	}

	from, to := filter.period()
	work, err := db.q.ListWork(ctx, codingsqlite.ListWorkParams{Since: from, Before: to})
	if err != nil {
		return nil, fmt.Errorf("read when the agents worked: %w", err)
	}
	for _, row := range work {
		if s := picked[row.Session]; s != nil {
			activity.Spans = append(activity.Spans, Span{Session: s, From: timeOf(max(from, row.StartedAt)), To: timeOf(min(to, row.EndedAt))})
		}
	}
	return activity, nil
}

// addCut adds the part of a quarter that is in the period of the filter, from the steps.
func (db *DB) addCut(ctx context.Context, activity *Activity, filter *Filter, quarter int64, sessions []int64, picked map[int64]*Session) error {
	from, to := filter.period()
	start := quarter * QuarterLength.Microseconds()
	params := codingsqlite.SumActivityParams{Since: max(from, start), Before: min(to, start+QuarterLength.Microseconds()), LongContext: longContext}
	for ids := range slices.Chunk(sessions, maxIDs) {
		params.Sessions = ids
		rows, err := db.q.SumActivity(ctx, params)
		if err != nil {
			return fmt.Errorf("read the steps of a part of a quarter: %w", err)
		}
		for i := range rows {
			row := &rows[i]
			activity.Slots = append(activity.Slots, quarterOf(picked[row.Session], &codingsqlite.Activity{
				Quarter: quarter, Model: row.Model,
				InputTokens: row.InputTokens, CacheWriteTokens: row.CacheWriteTokens, CacheReadTokens: row.CacheReadTokens, OutputTokens: row.OutputTokens,
				CostNanos: row.CostNanos, UnpricedAnswers: row.UnpricedAnswers,
			}))
			activity.For = activity.For.Add(partsOf(&codingsqlite.Spending{
				SetupTokens: row.SetupTokens, SetupNanos: row.SetupNanos, HistoryTokens: row.HistoryTokens, HistoryNanos: row.HistoryNanos,
				LostTokens: row.LostTokens, LostNanos: row.LostNanos, FreshTokens: row.FreshTokens, FreshNanos: row.FreshNanos,
				OutputTokens: row.MainOutputTokens, OutputNanos: row.MainOutputNanos,
				SubagentTokens: row.SubagentTokens, SubagentNanos: row.SubagentNanos, LongTokens: row.LongTokens, LongNanos: row.LongNanos,
			}))
		}
	}
	return nil
}

// Count is how many sessions a filter picks, and how many of them have a problem.
type Count struct {
	Sessions, WithProblems int
}

// Counts counts the sessions of each filter.
func (db *DB) Counts(ctx context.Context, filters []Filter) ([]Count, error) {
	all, err := db.allSessions(ctx)
	if err != nil {
		return nil, err
	}
	counts := make([]Count, len(filters))
	for i := range filters {
		picked, err := db.pick(ctx, all, &filters[i])
		if err != nil {
			return nil, err
		}
		counts[i].Sessions = len(picked)
		for _, s := range picked {
			counts[i].WithProblems += int(flag(s.HasProblem()))
		}
	}
	return counts, nil
}

// ProblemKinds returns the facts that make a session one with a problem.
func ProblemKinds() []FactKind { return slices.Clone(problemFacts) }

// Times returns how often a session has one of ProblemKinds, or 0 when that is no fact of it.
func (s *Session) Times(kind FactKind) int {
	switch {
	case !s.has(kind):
		return 0
	case kind == FailedAgain:
		return int(s.row.FailedAgain)
	case kind == SaidPassed:
		return int(s.row.SaidWrongly)
	case kind == UnmarkedFailures:
		return int(s.row.UnmarkedFailures)
	case kind == BlockedCalls:
		return int(s.row.BlockedCalls)
	default:
		return 1
	}
}

// OnlyInherited reports whether every step of the session is a copy that counts in another one.
func (s *Session) OnlyInherited() bool { return s.Steps == 0 && s.row.InheritedSteps > 0 }

// Limits is what the file cannot say.
type Limits struct {
	Settings
	// ReadUpTo is the time of the newest step in the file, or zero.
	ReadUpTo time.Time
	// Oldest is the time of the first step of the sessions that the filter picks, or zero.
	Oldest time.Time
	// SkippedLines is how many lines of the histories of these sessions are not valid.
	SkippedLines int64
}

// Limits reads what the file cannot say about the projects, agents and machines of a filter. The
// period makes no difference.
func (db *DB) Limits(ctx context.Context, filter *Filter) (*Limits, error) {
	settings, err := db.Settings(ctx)
	if err != nil {
		return nil, err
	}
	all, err := db.allSessions(ctx)
	if err != nil {
		return nil, err
	}
	ever := *filter
	ever.From, ever.To = time.Time{}, time.Time{}
	picked, err := db.pick(ctx, all, &ever)
	if err != nil {
		return nil, err
	}
	skipped, err := db.q.ListSkippedLines(ctx)
	if err != nil {
		return nil, fmt.Errorf("read which lines are not valid: %w", err)
	}
	limits := &Limits{Settings: settings}
	for i := range all {
		s := &all[i]
		if s.LastActivity.After(limits.ReadUpTo) {
			limits.ReadUpTo = s.LastActivity
		}
		if picked[s.row.ID] != nil && s.row.StartedAt != nil && (limits.Oldest.IsZero() || s.StartedAt.Before(limits.Oldest)) {
			limits.Oldest = s.StartedAt
		}
	}
	for _, row := range skipped {
		if picked[row.Session] != nil {
			limits.SkippedLines += row.Lines
		}
	}
	return limits, nil
}
