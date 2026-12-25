package main

import (
	"bytes"
	"database/sql"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/coding"
)

// doctor reports the version, the data file, its schema, whether a program has it open and the
// port, and changes nothing: before the first start it creates no file.
func TestDoctor(t *testing.T) {
	home := setTestEnv(t)
	path := filepath.Join(home, "coding.db")

	out, err := runCommand(t, nil, "doctor")
	require.NoError(t, err, out)
	for _, want := range []string{
		"Version:  dev (commit unknown, built unknown)\n",
		"Data:     " + path + " (not created yet: crossrig creates it when you let it read your sessions)\n",
		"Port:     127.0.0.1:0 is free\n",
	} {
		assert.Contains(t, out, want)
	}
	assert.NoDirExists(t, home, "doctor must not create CROSSRIG_HOME")

	_, err = runCommand(t, nil, "demo")
	require.NoError(t, err)
	files, err := fs.Glob(codingFile.Migrations, "*.sql")
	require.NoError(t, err)
	var serveOut bytes.Buffer
	_, stop := startServer(t, serveOptions{out: &serveOut})
	consoleURL, port := requireRunningAt(t, serveOut.String())
	t.Setenv("PORT", strconv.Itoa(port))
	out, err = runCommand(t, nil, "doctor")
	require.NoError(t, err, out)
	for _, want := range []string{
		"Data:     " + path + "\n",
		"Size:     ",
		"Schema:   " + strconv.Itoa(len(files)) + "\n",
		"In use:   yes: a server or another program has the file open\n",
		"Port:     127.0.0.1:" + strconv.Itoa(port) + " is in use by a Crossrig server: " + consoleURL +
			" (it may use another data folder)\n",
	} {
		assert.Contains(t, out, want)
	}

	stop()
	out, err = runCommand(t, nil, "doctor")
	require.NoError(t, err, out)
	assert.Contains(t, out, "In use:   no\n")

	// A file of a newer version is a problem.
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE schema_versions SET version = 99")
	require.NoError(t, err)
	require.NoError(t, db.Close())
	out, err = runCommand(t, nil, "doctor")
	require.EqualError(t, err, "doctor found 1 problem(s)")
	assert.Contains(t, out, "Schema:   PROBLEM: 99: this binary knows "+strconv.Itoa(len(files))+", so it cannot open the file: run a newer crossrig\n")
}

// A file that is not an SQLite database is a problem, and doctor names the way out.
func TestDoctorOnAFileThatIsNotADatabase(t *testing.T) {
	home := setTestEnv(t)
	path := filepath.Join(home, "coding.db")
	require.NoError(t, os.MkdirAll(home, 0o700))
	require.NoError(t, os.WriteFile(path, bytes.Repeat([]byte("not a database "), 512), 0o600))

	out, err := runCommand(t, nil, "doctor")
	require.EqualError(t, err, "doctor found 1 problem(s)")
	assert.Regexp(t, `Schema:   PROBLEM: .*file is not a database.*: run crossrig reset to start over `+
		`\(this deletes the data\)\n`, out)
}

// A port that another program holds is a problem only when PORT names it: without
// PORT the server takes the next free port.
func TestDoctorReportsAPortThatAnotherProgramHolds(t *testing.T) {
	setTestEnv(t)
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	otherURL, err := url.Parse(other.URL)
	require.NoError(t, err)
	t.Setenv("PORT", otherURL.Port())

	out, err := runCommand(t, nil, "doctor")
	require.EqualError(t, err, "doctor found 1 problem(s)")
	assert.Contains(t, out, "Port:     PROBLEM: "+otherURL.Host+" is in use by another program, and PORT is set, "+
		"so crossrig cannot start")
}

// The report needs the data file, and does not create it.
func TestDoctorReport(t *testing.T) {
	home := setTestEnv(t)
	t.Setenv("LOG_LEVEL", "")
	out, err := runCommand(t, nil, "doctor", "--report")
	require.ErrorContains(t, err, "no session histories", out)
	assert.NoDirExists(t, home)

	db, err := coding.Open(t.Context(), filepath.Join(home, "coding.db"))
	require.NoError(t, err)
	require.NoError(t, db.Close())
	out, err = runCommand(t, nil, "doctor", "--report")
	require.NoError(t, err, out)
	assert.Contains(t, out, "Sessions: 0, text stored: true, text kept for 90 days\n")
	assert.NotContains(t, out, home)
}
