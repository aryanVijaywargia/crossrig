package sqlite

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Open configures each connection pool, and a second Close returns the first one's
// result instead of panicking.
func TestOpenConfiguresTheConnections(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := OpenFile(ctx, filepath.Join(t.TempDir(), "crossrig.db"), Component{Name: "test", Migrations: fstest.MapFS{}})
	require.NoError(t, err)

	tests := []struct {
		db     *sql.DB
		pragma string
		want   string
	}{
		{s.write, "journal_mode", "wal"},
		{s.write, "synchronous", "2"}, // FULL: an acknowledged commit survives an OS crash
		{s.write, "checkpoint_fullfsync", "1"},
		{s.write, "foreign_keys", "1"},
		{s.write, "busy_timeout", "5000"},
		{s.read, "query_only", "1"},
		{s.read, "busy_timeout", "5000"},
		{s.read, "cache_size", "-500"}, // 500 KiB: an idle server keeps what a scan fills
	}
	for _, tt := range tests {
		var got string
		require.NoError(t, tt.db.QueryRowContext(ctx, "PRAGMA "+tt.pragma).Scan(&got))
		assert.Equal(t, tt.want, got, tt.pragma)
	}

	require.NoError(t, s.Close())
	require.NoError(t, s.Close())
}

// fileURI escapes the characters that a file: URI gives a meaning ('?', '#', '%') and a
// Windows path's backslashes; SQLite decodes each %HH back to its byte. The URI of a
// Windows path is the same on every OS, so this runs everywhere.
func TestFileURI(t *testing.T) {
	t.Parallel()
	tests := []struct{ path, want string }{
		{`C:\Users\me\.crossrig\crossrig.db`, `file:C:%5CUsers%5Cme%5C.crossrig%5Ccrossrig.db`},
		{`C:\Users\Jo Doe\a?b#c%d.db`, `file:C:%5CUsers%5CJo%20Doe%5Ca%3Fb%23c%25d.db`},
		{"/home/me/.crossrig/crossrig.db", "file:/home/me/.crossrig/crossrig.db"},
	}
	for _, tt := range tests {
		got := fileURI(tt.path)
		assert.Equal(t, tt.want, got)
		decoded, err := url.PathUnescape(strings.TrimPrefix(got, "file:"))
		require.NoError(t, err)
		assert.Equal(t, tt.path, decoded)
	}
}
