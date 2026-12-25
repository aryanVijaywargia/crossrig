package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/claudecode"
	"github.com/aryanvijaywargia/crossrig/internal/agentlog/samplekit"
	"github.com/aryanvijaywargia/crossrig/internal/coding"
)

// mcpClient is a client of a `crossrig mcp serve` process. The client reads the standard
// output of the process as JSON-RPC messages and fails on any other line.
type mcpClient struct {
	*mcp.ClientSession
	stderr *bytes.Buffer
}

// startMCP starts crossrig mcp serve with args and the environment of the test.
func startMCP(t *testing.T, args ...string) *mcpClient {
	t.Helper()
	self, err := os.Executable()
	require.NoError(t, err)
	client := &mcpClient{stderr: &bytes.Buffer{}}
	cmd := exec.Command(self, append([]string{"mcp", "serve"}, args...)...)
	cmd.Env = append(os.Environ(), testProgramEnv+"=1")
	cmd.Stderr = client.stderr
	client.ClientSession, err = mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).
		Connect(context.Background(), &mcp.CommandTransport{Command: cmd}, nil)
	require.NoError(t, err)
	return client
}

// stop ends the process as a client does, and checks that it logged nothing.
func (c *mcpClient) stop(t *testing.T) {
	t.Helper()
	require.NoError(t, c.Close(), "the process must exit with status 0 when its input ends")
	assert.Empty(t, c.stderr.String())
}

// result calls a tool and decodes its result into out.
func (c *mcpClient) result(t *testing.T, tool string, args map[string]any, out any) {
	t.Helper()
	result, err := c.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	require.NoError(t, err)
	text := result.Content[0].(*mcp.TextContent).Text
	require.False(t, result.IsError, "%s: %s", tool, text)
	require.NoError(t, json.Unmarshal([]byte(text), out))
}

// codingHome has a coding.db with the made-up sessions of WriteFacts in CROSSRIG_HOME.
func codingHome(t *testing.T) (string, *samplekit.Facts) {
	t.Helper()
	ctx, home, histories := context.Background(), setTestEnv(t), t.TempDir()
	facts, err := samplekit.WriteFacts(histories, samplekit.Options{End: time.Now()})
	require.NoError(t, err)
	path := filepath.Join(home, "coding.db")
	service := coding.NewService(path)
	require.NoError(t, service.Consent(ctx, []agentlog.Agent{agentlog.ClaudeCode}, coding.SettingsChange{}))
	require.NoError(t, service.Close())
	db, err := coding.Open(ctx, path)
	require.NoError(t, err)
	_, err = db.ReadOnce(ctx, claudecode.NewHistory(filepath.Join(histories, "claude", "projects")))
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return home, facts
}

// A coding agent asks about the project of the folder that it works in, without a running server.
func TestMCPServeCoding(t *testing.T) {
	home, facts := codingHome(t)
	before, err := os.ReadFile(filepath.Join(home, "coding.db"))
	require.NoError(t, err)
	t.Setenv("CLAUDE_PROJECT_DIR", facts.Folder)
	client := startMCP(t, "--console-url", "http://localhost:9000/")
	listed, err := client.ListTools(context.Background(), nil)
	require.NoError(t, err)
	assert.Len(t, listed.Tools, 11)
	var answer struct {
		Project string
		URL     string
	}
	client.result(t, "coding_overview", map[string]any{"days": 90}, &answer)
	assert.Equal(t, facts.Name, answer.Project)
	assert.Equal(t, "http://localhost:9000/agents", answer.URL)
	result, err := client.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "coding_check_command", Arguments: map[string]any{"command": "npm run check:ports"},
	})
	require.NoError(t, err)
	assert.Contains(t, result.Content[0].(*mcp.TextContent).Text, "pnpm --filter ports verify")
	client.stop(t)
	after, err := os.ReadFile(filepath.Join(home, "coding.db"))
	require.NoError(t, err)
	assert.Equal(t, before, after, "it only reads")

	// Without the variable of Claude Code, the folder of the process counts.
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	client = startMCP(t)
	client.result(t, "coding_overview", nil, &answer)
	client.stop(t)
}

func TestMCPServeCoding_WithoutAFile(t *testing.T) {
	home := setTestEnv(t)
	client := startMCP(t)
	var answer struct {
		FirstUse bool `json:"first_use"`
	}
	client.result(t, "coding_overview", nil, &answer)
	assert.True(t, answer.FirstUse)
	client.stop(t)
	assert.NoFileExists(t, filepath.Join(home, "coding.db"), "nothing is written before the user allows it")

	refuses := func(want string, args ...string) {
		t.Helper()
		out, err := runCommand(t, strings.NewReader(""), append([]string{"mcp", "serve"}, args...)...)
		require.ErrorContains(t, err, want)
		assert.Empty(t, out)
	}
	refuses(`--console-url "ftp://x"`, "--console-url", "ftp://x")
	t.Setenv("CROSSRIG_AI_DISABLED", "1")
	refuses("CROSSRIG_AI_DISABLED is set")
}
