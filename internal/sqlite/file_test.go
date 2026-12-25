package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/continua-ai/continua/internal/sqlite"
)

// notes is a component for the tests, with two migrations.
var notes = sqlite.Component{Name: "notes", Migrations: fstest.MapFS{
	"0001_init.sql": {Data: []byte("CREATE TABLE notes (id INTEGER PRIMARY KEY, text TEXT NOT NULL) STRICT;")},
	"0002_when.sql": {Data: []byte("ALTER TABLE notes ADD COLUMN written_at INTEGER;")},
}}

func openNotes(t *testing.T, path string) *sqlite.File {
	t.Helper()
	f, err := sqlite.OpenFile(context.Background(), path, notes)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, f.Close()) })
	return f
}

func addNote(t *testing.T, f *sqlite.File) {
	t.Helper()
	require.NoError(t, f.WithSQLTx(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO notes (text) VALUES ('a')")
		return err
	}))
}

func countNotes(t *testing.T, f *sqlite.File) (count int) {
	t.Helper()
	require.NoError(t, f.ReadDB().QueryRow("SELECT count(*) FROM notes").Scan(&count))
	return count
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}

// OpenFile creates the file's directory, as the data folder on the first start, readable by
// its owner only.
func TestOpenFileCreatesTheDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "home", "nested")
	openNotes(t, filepath.Join(dir, "continua.db"))
	info, err := os.Stat(dir)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	if runtime.GOOS != "windows" {
		assert.Equal(t, os.FileMode(0o700), info.Mode().Perm())
	}
}

// The file and its WAL and shared-memory files hold the user's data: only the owner may read
// them, also in a home that other users can list, such as a Docker volume. A file that exists
// keeps its mode.
func TestOpenFileCreatesTheFilesForTheOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix file modes")
	}
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o755))
	path := filepath.Join(dir, "continua.db")
	addNote(t, openNotes(t, path)) // a write, so the WAL holds a commit

	for _, file := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(file)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), file)
	}

	shared := filepath.Join(dir, "shared.db")
	require.NoError(t, os.WriteFile(shared, nil, 0o640))
	require.NoError(t, os.Chmod(shared, 0o640))
	openNotes(t, shared)
	info, err := os.Stat(shared)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

// OpenFileReadOnly reads a file that the server migrated, while the server has it open too,
// and writes nothing: no file where there is none, no row, no migration. It refuses a file
// whose schema version is not this binary's.
func TestOpenFileReadOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()

	missing := filepath.Join(dir, "missing.db")
	_, err := sqlite.OpenFileReadOnly(ctx, missing, notes)
	require.ErrorIs(t, err, os.ErrNotExist)
	assert.NoFileExists(t, missing)

	path := filepath.Join(dir, "continua.db")
	server := openNotes(t, path)
	addNote(t, server)

	reader, err := sqlite.OpenFileReadOnly(ctx, path, notes)
	require.NoError(t, err)
	assert.Equal(t, 1, countNotes(t, reader))
	require.ErrorIs(t, reader.WithSQLTx(ctx, func(*sql.Tx) error { return nil }), sqlite.ErrReadOnly)
	_, err = reader.ReadDB().Exec("DELETE FROM notes")
	require.ErrorContains(t, err, "readonly")
	require.NoError(t, reader.Close())
	assert.Equal(t, 1, countNotes(t, server))

	db := openFile(t, path)
	for _, tc := range []struct {
		shift     int
		wantErrIs error
	}{
		{shift: 1, wantErrIs: sqlite.ErrSchemaTooNew},
		{shift: -2, wantErrIs: sqlite.ErrSchemaTooOld},
	} {
		_, err := db.Exec("UPDATE schema_versions SET version = version + ? WHERE component = 'notes'", tc.shift)
		require.NoError(t, err)
		_, err = sqlite.OpenFileReadOnly(ctx, path, notes)
		require.ErrorIs(t, err, tc.wantErrIs)
	}
}

// A reader creates the -wal and -shm files of a closed file and removes them at close.
// In a read-only directory it cannot, and OpenFileReadOnly says so.
func TestOpenFileReadOnly_InAReadOnlyDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a directory that the test user cannot write")
	}
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "continua.db")
	server, err := sqlite.OpenFile(context.Background(), path, notes)
	require.NoError(t, err)
	require.NoError(t, server.Close())

	reader, err := sqlite.OpenFileReadOnly(context.Background(), path, notes)
	require.NoError(t, err)
	assert.Zero(t, countNotes(t, reader))
	require.NoError(t, reader.Close())
	require.NoFileExists(t, path+"-shm")
	require.NoFileExists(t, path+"-wal")

	require.NoError(t, os.Chmod(dir, 0o555))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) })

	_, err = sqlite.OpenFileReadOnly(context.Background(), path, notes)
	require.ErrorContains(t, err, dir+" is read-only")
}

// Two Files on one path, one of them through a symbolic link, share the write gate: their
// transactions read and write in turn, and none is lost or fails as busy.
func TestWritersOfTwoFilesTakeTurns(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "continua.db")
	files := []*sqlite.File{openNotes(t, path)}
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(path, link); err != nil {
		t.Logf("no symbolic link here (%v): the second file has the same path", err)
		link = path
	}
	files = append(files, openNotes(t, link))
	addNote(t, files[0])

	const each = 20
	errs := make([]error, len(files))
	var wg sync.WaitGroup
	for i, f := range files {
		wg.Go(func() {
			for range each {
				errs[i] = errors.Join(errs[i], f.WithSQLTx(context.Background(), func(tx *sql.Tx) error {
					var count int
					if err := tx.QueryRow("SELECT coalesce(written_at, 0) FROM notes WHERE id = 1").Scan(&count); err != nil {
						return err
					}
					_, err := tx.Exec("UPDATE notes SET written_at = ? WHERE id = 1", count+1)
					return err
				}))
			}
		})
	}
	wg.Wait()
	require.NoError(t, errors.Join(errs...))
	var total int
	require.NoError(t, files[0].ReadDB().QueryRow("SELECT written_at FROM notes WHERE id = 1").Scan(&total))
	assert.Equal(t, len(files)*each, total)
}
