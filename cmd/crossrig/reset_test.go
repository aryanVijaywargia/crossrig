package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reset deletes the SQLite file in CROSSRIG_HOME and its WAL and shared-memory files, and
// no other file: not the write-lock file, not the other files in the home, and not a
// coding.db outside it. It changes nothing while a server has the file open, without
// --yes on a stdin that is not a terminal, or until the user answers y. A file that is
// not a database goes too.
func TestReset(t *testing.T) {
	home := setTestEnv(t)
	demo := func() {
		_, err := runCommand(t, nil, "demo")
		require.NoError(t, err)
	}
	demo()
	path := filepath.Join(home, "coding.db")
	outside := filepath.Join(filepath.Dir(home), "coding.db")
	others := []string{"coding.db.bak", "notes.txt"}
	require.NoError(t, os.WriteFile(outside, []byte("keep"), 0o600))
	for _, name := range others {
		require.NoError(t, os.WriteFile(filepath.Join(home, name), []byte("keep"), 0o600))
	}
	_, stop := startServer(t, serveOptions{out: &bytes.Buffer{}})
	withServer := dirNames(t, home)
	require.Contains(t, withServer, "coding.db-wal")

	_, err := runCommand(t, strings.NewReader("y\n"), "reset", "--yes")
	require.EqualError(t, err, "a server or another program has "+path+
		" open: stop it, then run crossrig reset again")
	assert.Equal(t, withServer, dirNames(t, home), "reset must delete nothing while the server runs")

	stop()
	before := dirNames(t, home)
	require.Contains(t, before, "coding.db")
	_, err = runCommand(t, strings.NewReader("y\n"), "reset")
	require.EqualError(t, err, "reset asks before it deletes, and stdin is not a terminal: "+
		"run crossrig reset --yes to delete without asking")
	assert.Equal(t, before, dirNames(t, home))

	for _, answer := range []string{"", "\n", "n\n", "no\n", "yes please\n"} {
		var out bytes.Buffer
		require.NoError(t, runReset(context.Background(), strings.NewReader(answer), true, &out, false))
		assert.Contains(t, out.String(), "Delete "+path+" (")
		assert.Contains(t, out.String(), "with the way back for what you switched off in their setup? This cannot be undone. [y/N] Nothing deleted.\n")
		assert.Equal(t, before, dirNames(t, home), "answer %q", answer)
	}

	remain := append([]string{"coding.db.write.lock"}, others...)
	var out bytes.Buffer
	require.NoError(t, runReset(context.Background(), strings.NewReader("Y\n"), true, &out, false))
	assert.Contains(t, out.String(), "Deleted "+path+".\n")
	assert.ElementsMatch(t, remain, dirNames(t, home))
	assert.FileExists(t, outside)

	demo()
	resetOut, err := runCommand(t, strings.NewReader(""), "reset", "--yes")
	require.NoError(t, err)
	assert.Equal(t, "Deleted "+path+".\n", resetOut)
	assert.ElementsMatch(t, remain, dirNames(t, home))
	resetOut, err = runCommand(t, strings.NewReader(""), "reset", "--yes")
	require.NoError(t, err)
	assert.Equal(t, "Nothing to reset: "+path+" does not exist.\n", resetOut)
	assert.FileExists(t, outside)

	require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte("not a database "), 512), 0o600))
	resetOut, err = runCommand(t, strings.NewReader(""), "reset", "--yes")
	require.NoError(t, err)
	assert.Equal(t, "Deleted "+path+".\n", resetOut)
	assert.ElementsMatch(t, remain, dirNames(t, home))
}

// A reset that stdin cannot confirm refuses before it opens the file, whose WAL SQLite
// would otherwise move into it. A character device that is not a terminal, such
// as the null device of a cron job, cannot confirm either.
func TestResetWithoutConfirmationTouchesNothing(t *testing.T) {
	home := setTestEnv(t)
	_, err := runCommand(t, nil, "demo")
	require.NoError(t, err)
	path := filepath.Join(home, "coding.db")
	leaveWAL(t, path)
	before := readFiles(t, path, path+"-wal")

	null, err := os.Open(os.DevNull)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, null.Close()) })
	for _, in := range []io.Reader{strings.NewReader("y\n"), null} {
		_, err := runCommand(t, in, "reset")
		require.ErrorContains(t, err, "stdin is not a terminal")
		assert.Equal(t, before, readFiles(t, path, path+"-wal"))
		assert.NoFileExists(t, path+"-shm")
	}
}

// leaveWAL leaves the SQLite file at path with a WAL that holds a commit and no
// connection, as a crash of the server would.
func leaveWAL(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=wal_autocheckpoint(0)")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("UPDATE schema_versions SET version = version")
	require.NoError(t, err)
	files := readFiles(t, path, path+"-wal")
	// The last connection moves the WAL into the file as it closes, and deletes it.
	require.NoError(t, db.Close())
	require.NoFileExists(t, path+"-wal")
	for name, content := range files {
		require.NoError(t, os.WriteFile(name, content, 0o600))
	}
}

func readFiles(t *testing.T, paths ...string) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte, len(paths))
	for _, path := range paths {
		content, err := os.ReadFile(path)
		require.NoError(t, err)
		files[path] = content
	}
	return files
}

// dirNames lists the files in dir.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}
