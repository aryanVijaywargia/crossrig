package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog/antigravity"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/claudecode"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/codex"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/cursor"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/grok"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/opencode"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/pi"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/samplekit"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/config"
)

func demoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "demo",
		Short: "Load made-up sessions, to look around",
		Long: `Load made-up sessions of coding agents into $CROSSRIG_HOME/coding.db. It reads no session of
yours. A server that runs shows them after a restart. To keep them apart from your own data, set
CROSSRIG_HOME to another folder.

demo logs only warnings and errors unless LOG_LEVEL is set.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDemo(cmd.Context(), cmd.OutOrStdout())
		},
	}
}

// runDemo writes made-up session histories to a temporary folder and reads them as the
// server reads real ones. It gives no consent, so the server still reads nothing.
func runDemo(ctx context.Context, out io.Writer) (err error) {
	if err := applyLogLevel(slog.LevelWarn); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	path := cfg.DataFile()
	dir, err := os.MkdirTemp("", "crossrig-demo-")
	if err != nil {
		return fmt.Errorf("make a folder for the sample sessions: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	options := samplekit.Options{End: time.Now()}
	if _, err := samplekit.Write(dir, options); err != nil {
		return err
	}
	if _, err := samplekit.WriteCodex(dir, options); err != nil {
		return err
	}
	for _, write := range []func(string, samplekit.Options) error{samplekit.WriteOpenCode, samplekit.WriteAntigravity, samplekit.WritePi, samplekit.WriteGrok, samplekit.WriteCursor} {
		if err := write(dir, options); err != nil {
			return err
		}
	}

	announceMigration(ctx, out, path, codingFile)
	db, err := coding.Open(ctx, path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	progress, err := db.ReadOnce(ctx,
		claudecode.NewHistory(filepath.Join(dir, "claude", "projects")),
		codex.NewHistory(filepath.Join(dir, "codex")),
		opencode.NewHistory(opencode.Places{Data: filepath.Join(dir, "opencode"), Config: filepath.Join(dir, "opencode-config")}),
		antigravity.NewHistory(filepath.Join(dir, "gemini")),
		pi.NewHistory(filepath.Join(dir, "pi")),
		grok.NewHistory(filepath.Join(dir, "grok", "sessions")),
		cursor.NewHistory(filepath.Join(dir, "cursor", "projects")),
	)
	if err != nil {
		return err
	}
	if progress.FilesFailed != 0 {
		return fmt.Errorf("%d of %d sample files could not be read", progress.FilesFailed, progress.FilesTotal)
	}
	fmt.Fprintf(out, "Read %d files with made-up sessions into %s.\n", progress.FilesDone, path)
	fmt.Fprintf(out, "Restart the server (`crossrig`) and open %s/agents\n", serverURL(cfg.Server.Host, cfg.Server.Port))
	return nil
}
