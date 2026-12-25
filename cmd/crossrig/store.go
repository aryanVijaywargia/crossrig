package main

import (
	"context"
	"fmt"
	"io"

	codingschema "github.com/aryanvijaywargia/crossrig/db/schema/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/sqlite"
)

// codingFile is what the data file holds.
var codingFile = sqlite.Component{Name: coding.SchemaComponent, Migrations: codingschema.Migrations}

// announceMigration prints a line when an earlier version wrote the SQLite file at path. Opening the
// file changes it to this version, and nothing else shows meanwhile.
func announceMigration(ctx context.Context, out io.Writer, path string, component sqlite.Component) {
	// What cannot be read here fails again when the file opens, with its reason.
	if old, err := sqlite.NeedsMigration(ctx, path, component); err != nil || !old {
		return
	}
	size, wal, err := sqlite.Sizes(path)
	if err != nil {
		return
	}
	fmt.Fprintf(out, "Changing %s (%s) to the format of this version. It happens once, and takes some minutes when the "+
		"file is large. You can stop it: the file then stays as it was, and the next start begins again.\n", path, byteSize(size+wal))
}
