package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/aryanvijaywargia/crossrig/internal/agentsetup"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
	"github.com/aryanvijaywargia/crossrig/internal/config"
	"github.com/aryanvijaywargia/crossrig/internal/mcpserver"
)

// mcpCmd is the parent of the MCP commands.
func mcpCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Connect coding agents to Crossrig over MCP",
	}
	cmd.AddCommand(mcpServeCmd())
	return cmd
}

func mcpServeCmd() *cobra.Command {
	var consoleURL string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Answer a coding agent about its past sessions",
		Long: `Run an MCP server on standard input and output. Put the command in the MCP configuration of a
coding agent, which starts it.

Its tools answer about the past sessions of your coding agents: how a command went, what goes
wrong, which skills are used. They read only the project of the folder in which the agent runs,
from coding.db in $CROSSRIG_HOME, which has the sessions that you let Crossrig read. For a project
without that permission, coding_checkup lets the agent ask you, and reads its sessions after a yes.
coding_clean_up changes the settings of the agents, and only after you said yes to its question.
coding_skill_test saves the test of a skill beside coding.db and tries its checks. Only you start
its runs. With CROSSRIG_AI_DISABLED=1 the server does not start.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMCPServe(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), consoleURL)
		},
	}
	cmd.Flags().StringVar(&consoleURL, "console-url", "",
		"the `URL` that links in the results start with (default: from HOST and PORT, http://127.0.0.1:8080)")
	return cmd
}

// runMCPServe serves one client on in and out until in ends. Only protocol messages go to
// out.
func runMCPServe(ctx context.Context, in io.Reader, out io.Writer, consoleURL string) error {
	if err := applyLogLevel(slog.LevelWarn); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.AgentsOff {
		return errors.New("CROSSRIG_AI_DISABLED is set, so no agent gets an answer from Crossrig")
	}
	if consoleURL == "" {
		consoleURL = serverURL(cfg.Server.Host, cfg.Server.Port)
	}
	u, err := url.Parse(consoleURL)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || strings.ContainsAny(consoleURL, "?#") {
		return fmt.Errorf("--console-url %q must be an http:// or https:// URL without a query or a fragment", consoleURL)
	}
	source, err := codingSource(cfg.DataFile())
	if err != nil {
		return err
	}
	server := mcpserver.New(&mcpserver.Options{Coding: source, ConsoleURL: strings.TrimSuffix(consoleURL, "/"), Version: version})
	return server.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(in), Writer: nopWriteCloser{out}})
}

// codingSource returns the sessions of the coding agents, for the folder in which the agent runs.
// A missing file is no error: the tools say what the user can do.
func codingSource(path string) (*mcpserver.Coding, error) {
	// Claude Code names the folder of the project. Others start their servers in it.
	folder := os.Getenv("CLAUDE_PROJECT_DIR")
	if folder == "" {
		var err error
		if folder, err = os.Getwd(); err != nil {
			return nil, fmt.Errorf("find the folder of the project: %w", err)
		}
	}
	places, err := agentsetup.DefaultPlaces()
	if err != nil {
		return nil, err
	}
	return &mcpserver.Coding{Path: path, Folder: folder, Histories: coding.LocalHistories(), Places: places}, nil
}

// nopWriteCloser keeps standard output open when the MCP session ends.
type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
