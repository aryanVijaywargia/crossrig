// Package sqlite opens the SQLite file that holds the data, and migrates it. It knows no table:
// internal/coding has them.
//
// Connections. A File opens the file twice: one write connection (MaxOpenConns 1,
// _txlock=immediate) and a pool of query_only read connections. Every write
// transaction opens with BEGIN IMMEDIATE, so it holds the database's one write lock
// from its first statement: a transaction that reads and then writes cannot fail with
// SQLITE_BUSY between the two, and a read inside it keeps every other writer off the
// rows it read. The file is in WAL mode, so readers never wait for the writer.
//
// Prepared statements. Open prepares the queries of the component once on the write
// connection. Preparing a query at each call costs most of the time of a small write.
//
// Durability. synchronous=FULL syncs the WAL at each commit, so a commit survives a crash
// of the process or of the OS. On Linux it also survives a power loss. On macOS, fsync does
// not flush the drive's cache, so a power loss can still lose the commits since the last
// checkpoint: checkpoint_fullfsync makes each checkpoint flush it.
//
// Write gate. Before BEGIN IMMEDIATE, a writer takes a flock on <file>.write.lock, next
// to the real file when the path is a symbolic link.
// SQLite's busy handler polls with sleeps and keeps no queue, so a writer in one
// process could wait seconds while writers in another process took the lock in turn;
// the kernel hands the flock to the next waiter when it is released. Every
// process that writes the file must take the gate. Open also holds it while it opens
// the first connection and migrates, because two connections that switch a new file to
// WAL at the same moment can fail with SQLITE_BUSY without waiting for busy_timeout.
// A writer outside the gate, such as a sqlite3 shell in a transaction or a backup tool,
// still holds SQLite's write lock: Open, which migrates in a BEGIN IMMEDIATE
// transaction, and every write fail with SQLITE_BUSY after busy_timeout (5 s) while it
// does.
package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	moderncsqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrReadOnly reports a write to a file that OpenFileReadOnly opened.
var ErrReadOnly = errors.New("sqlite: the file is open read-only")

// ErrSchemaTooOld reports a file whose schema version is older than the migrations this
// binary holds. The next continua serve migrates it.
var ErrSchemaTooOld = errors.New("database schema is older than this binary")

// OpenFileReadOnly opens the SQLite file at path for reads only, for a process that must not
// change the data of a file that the server may be using. It never creates the file, applies no
// migration and runs no background work, and each write fails with ErrReadOnly. Its connections
// are query-only and not mode=ro, as in SchemaVersions: SQLite needs the -wal and -shm files for
// a read, and the last connection removes them at close. So the directory must be writable. The
// schema version of the component must be the one this binary migrates to: an older one fails
// with ErrSchemaTooOld, a newer one with ErrSchemaTooNew. It does not prepare the component.
// Each connection runs the statements of setup first, which can make temporary views.
func OpenFileReadOnly(ctx context.Context, path string, component Component, setup ...string) (*File, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := checkSchemaVersion(ctx, path, component); err != nil {
		return nil, err
	}
	connector, err := moderncsqlite.NewConnector(fileURI(path) + "?mode=rw&" + component.readPragmas())
	if err != nil {
		return nil, fmt.Errorf("open %s for reads: %w", path, err)
	}
	read := sql.OpenDB(setupConnector{Connector: connector, setup: setup})
	read.SetMaxOpenConns(readConns)
	read.SetMaxIdleConns(readConns)
	return &File{path: path, read: read}, nil
}

// setupConnector opens query-only connections that have run some statements before.
type setupConnector struct {
	driver.Connector
	setup []string
}

func (c setupConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil || len(c.setup) == 0 {
		return conn, err
	}
	// A query-only connection makes no temporary view either.
	statements := slices.Concat([]string{"PRAGMA query_only = 0"}, c.setup, []string{"PRAGMA query_only = 1"})
	for _, statement := range statements {
		if _, err := conn.(driver.ExecerContext).ExecContext(ctx, statement, nil); err != nil {
			return nil, errors.Join(fmt.Errorf("set up a connection: %w", err), conn.Close())
		}
	}
	return conn, nil
}

// checkSchemaVersion fails unless the component of the file at path has the version that this
// binary migrates to.
func checkSchemaVersion(ctx context.Context, path string, component Component) error {
	migrations, err := fs.Glob(component.Migrations, "*.sql")
	if err != nil {
		return fmt.Errorf("list %s migrations: %w", component.Name, err)
	}
	versions, err := SchemaVersions(ctx, path)
	var sqliteErr *moderncsqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_READONLY_DIRECTORY {
		return fmt.Errorf("SQLite must create its -wal and -shm files for a read, and %s is read-only: %w", filepath.Dir(path), err)
	}
	if err != nil {
		return err
	}
	version := versions[component.Name]
	switch {
	case version > len(migrations):
		return fmt.Errorf("%w: %s has %s schema version %d, this binary knows %d", ErrSchemaTooNew, path, component.Name, version, len(migrations))
	case version < len(migrations):
		return fmt.Errorf("%w: %s has %s schema version %d, this binary migrates to %d", ErrSchemaTooOld, path, component.Name, version, len(migrations))
	}
	return nil
}

// IsNotADatabase reports whether err says that the file is not an SQLite database, or is
// a damaged one: SQLITE_NOTADB or SQLITE_CORRUPT.
func IsNotADatabase(err error) bool {
	var sqliteErr *moderncsqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}
	code := sqliteErr.Code() & 0xff
	return code == sqlite3.SQLITE_NOTADB || code == sqlite3.SQLITE_CORRUPT
}

// IsUniqueViolation reports whether err is a write that a unique index refused.
func IsUniqueViolation(err error) bool {
	var sqliteErr *moderncsqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}

// isBusy reports whether err is SQLite's SQLITE_BUSY, or one of its extended codes: a
// lock that another connection held past busy_timeout.
func isBusy(err error) bool {
	var sqliteErr *moderncsqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY
}
