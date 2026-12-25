package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
)

// crossrig demo reads the made-up sessions, twice the same ones, and gives no consent.
func TestDemo(t *testing.T) {
	home, temporary := setTestEnv(t), t.TempDir()
	t.Setenv("TMPDIR", temporary)
	path := filepath.Join(home, "coding.db")
	for range 2 {
		out, err := runCommand(t, nil, "demo")
		require.NoError(t, err)
		assert.Regexp(t, `^Read \d\d files with made-up sessions into `+regexp.QuoteMeta(path)+`\.\n`, out)
	}
	left, err := os.ReadDir(temporary)
	require.NoError(t, err)
	assert.Empty(t, left)
	db, err := coding.Open(context.Background(), path)
	require.NoError(t, err)
	defer db.Close()
	agents, err := db.Consents(context.Background())
	require.NoError(t, err)
	assert.Empty(t, agents)
}
