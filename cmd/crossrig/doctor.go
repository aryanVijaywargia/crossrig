package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	codingschema "github.com/aryanvijaywargia/crossrig/db/schema/coding"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/config"
	"github.com/aryanvijaywargia/crossrig/internal/sqlite"
)

// healthTimeout bounds a health request: a server on this machine answers at once,
// and another program on the port may never answer.
const healthTimeout = 2 * time.Second

func doctorCmd() *cobra.Command {
	var report bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the version, the data and the port",
		Long: `Print the version, where the data is and its size, its schema version, whether a program has
the file open, and whether the port is free or a Crossrig server answers on it. It exits with
status 1 when a check finds a problem that stops the server from starting or from reading its data.

doctor writes no data: it does not create the file and applies no migration. When no program has
the file open and a crash left its WAL file behind, SQLite moves that WAL into the file as
doctor's check closes it, as the next start would. The data stays the same.

With --report it prints something else: how well Crossrig reads the session histories of your
coding agents, for a bug report. It has only counts and version numbers, and no text, path or
name from a history.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if report {
				return runCodingReport(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr())
			}
			return runDoctor(cmd.Context(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&report, "report", false, "print only counts about the session histories, safe to share")
	return cmd
}

// runCodingReport prints the report of the session histories. It opens the data file as the
// server does, and creates none.
func runCodingReport(ctx context.Context, out, notes io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	path := cfg.DataFile()
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return errors.New("there are no session histories of coding agents yet: start crossrig and let it read them")
	}
	announceMigration(ctx, notes, path, codingFile)
	db, err := coding.Open(ctx, path)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Crossrig %s (commit %s)\n", version, commit)
	return errors.Join(db.WriteReport(ctx, out), db.Close())
}

// doctorReport prints the checks' lines and counts the problems.
type doctorReport struct {
	out      io.Writer
	problems int
}

func (r *doctorReport) line(label, format string, args ...any) {
	fmt.Fprintf(r.out, "%-10s%s\n", label+":", fmt.Sprintf(format, args...))
}

func (r *doctorReport) problem(label, format string, args ...any) {
	r.problems++
	r.line(label, "PROBLEM: "+format, args...)
}

func runDoctor(ctx context.Context, out io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	r := &doctorReport{out: out}
	r.line("Version", "%s (commit %s, built %s)", version, commit, date)
	doctorData(ctx, r, cfg.DataFile())
	doctorPort(ctx, r, &cfg.Server)
	if r.problems > 0 {
		return fmt.Errorf("doctor found %d problem(s)", r.problems)
	}
	return nil
}

// doctorData reports the data file at path.
func doctorData(ctx context.Context, r *doctorReport, path string) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		r.line("Data", "%s (not created yet: crossrig creates it when you let it read your sessions)", path)
		return
	}
	r.line("Data", "%s", path)
	file, wal, err := sqlite.Sizes(path)
	if err != nil {
		r.problem("Size", "%v", err)
	} else {
		r.line("Size", "%s (the file %s, its WAL %s)", byteSize(file+wal), byteSize(file), byteSize(wal))
	}

	known, err := fs.Glob(codingschema.Migrations, "*.sql")
	if err != nil {
		r.problem("Schema", "%v", err)
		return
	}
	versions, err := sqlite.SchemaVersions(ctx, path)
	switch version := versions[coding.SchemaComponent]; {
	case sqlite.IsNotADatabase(err):
		r.problem("Schema", "%v: run crossrig reset to start over (this deletes the data)", err)
	case err != nil:
		r.problem("Schema", "%v", err)
	case version > len(known):
		r.problem("Schema", "%d: this binary knows %d, so it cannot open the file: run a newer crossrig", version, len(known))
	case version < len(known):
		r.line("Schema", "%d: crossrig applies %d at the next start", version, len(known))
	default:
		r.line("Schema", "%d", version)
	}

	inUse, err := sqlite.InUse(ctx, path)
	switch {
	case err != nil:
		r.problem("In use", "%v", err)
	case inUse:
		r.line("In use", "yes: a server or another program has the file open")
	default:
		r.line("In use", "no")
	}
}

// doctorPort reports whether the server's port is free, and which Crossrig servers answer
// when it is not. A Crossrig server may use another CROSSRIG_HOME: doctor cannot tell.
func doctorPort(ctx context.Context, r *doctorReport, server *config.ServerConfig) {
	address := server.Address()
	listener, err := net.Listen("tcp", address)
	if err == nil {
		if err := listener.Close(); err != nil {
			r.problem("Port", "%v", err)
			return
		}
		r.line("Port", "%s is free", address)
		return
	}
	if server.PortSet {
		url := serverURL(server.Host, server.Port)
		if crossrigAnswers(ctx, url) {
			r.line("Port", "%s is in use by a Crossrig server: %s (it may use another data folder)", address, url)
			return
		}
		r.problem("Port", "%s is in use by another program, and PORT is set, so crossrig cannot start: %v", address, err)
		return
	}
	// A server that started without PORT took the first free port from the default (listen).
	var urls []string
	for port := config.DefaultPort; port <= config.DefaultPort+portFallbacks; port++ {
		if url := serverURL(server.Host, strconv.Itoa(port)); crossrigAnswers(ctx, url) {
			urls = append(urls, url)
		}
	}
	switch len(urls) {
	case 0:
		r.line("Port", "%s is in use by another program: crossrig takes the next free port", address)
	case 1:
		r.line("Port", "%s is in use, so crossrig takes the next free port: a Crossrig server answers at %s "+
			"(it may use another data folder)", address, urls[0])
	default:
		r.line("Port", "%s is in use, so crossrig takes the next free port: Crossrig servers answer at %s "+
			"(each may use another data folder)", address, strings.Join(urls, ", "))
	}
}

// crossrigAnswers reports whether a Crossrig server answers the health request at url.
func crossrigAnswers(ctx context.Context, url string) bool {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/health", http.NoBody)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var health struct {
		Status string `json:"status"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(resp.Body).Decode(&health) == nil && health.Status == "ok"
}

// byteSize formats n bytes in B, KB, MB, GB or TB, with one decimal from 1 KB.
func byteSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 3; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}
