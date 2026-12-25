package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asciiLower is lower() of SQLite.
func asciiLower(text string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, text)
}

func TestContainsText_AsSQLiteDoes(t *testing.T) {
	ctx := context.Background()
	file, err := OpenFile(ctx, filepath.Join(t.TempDir(), "a.db"), Component{Name: "test", Migrations: fstest.MapFS{}})
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	texts := []any{
		nil, "", "a", "A", "Port is Busy", "xport is busy", "port is bus", "PORT IS BUSy.", "zZzZ", "the \x00 Zero", "für KÖLN", "für Köln",
		"\u212a is no k", "aaaaaaab", "AAAB", strings.Repeat("q", 9000) + "Quit", `{"a":"say \"x\""}`, "100% of a_b",
	}
	parts := []any{nil, "a", "z", "port is busy", "busy", "zzz", "\x00", "köln", "k", "aab", "quit", "qq", `\"x`, "0% o", "a_b", "a.b"}
	for _, text := range texts {
		for _, part := range parts {
			var got int
			var want sql.NullInt64
			require.NoError(t, file.ReadDB().QueryRow("SELECT contains_text(?1, ?2), instr(lower(?1), ?2) > 0", text, part).Scan(&got, &want))
			if s, ok := text.(string); ok && strings.Contains(s, "\x00") {
				want.Int64 = 0 // lower() of SQLite stops there.
				if p, ok := part.(string); ok && strings.Contains(asciiLower(s), p) {
					want.Int64 = 1
				}
			}
			assert.Equal(t, int(want.Int64), got, "%q in %q", part, text)
		}
	}
	_, err = file.ReadDB().Exec("SELECT contains_text(1, 'a')")
	assert.Error(t, err)
}

func FuzzContainsText(f *testing.F) {
	f.Add("The Port is busy", "port")
	f.Add("aAaAab", "aab")
	f.Fuzz(func(t *testing.T, text, part string) {
		part = strings.ToValidUTF8(asciiLower(part), "?")
		text = strings.ToValidUTF8(text, "?")
		assert.Equal(t, strings.Contains(asciiLower(text), part), containsText(text, part))
	})
}
