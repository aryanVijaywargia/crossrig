package mcpserver_test

import (
	"bytes"
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aryanvijaywargia/crossrig/internal/agentlog"
	"github.com/aryanvijaywargia/crossrig/internal/mcpserver"
)

const consoleURL = "http://console.test:8080"

func connect(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	return connectWith(t, server, nil)
}

func connectWith(t *testing.T, server *mcp.Server, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	_, err := server.Connect(context.Background(), serverTransport, nil)
	require.NoError(t, err)
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, opts).Connect(context.Background(), clientTransport, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	return client
}

// call returns the text of a tool's result, and whether it is an error.
func call(t *testing.T, client *mcp.ClientSession, name string, args map[string]any) (text string, isError bool) {
	t.Helper()
	result, err := client.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	require.Len(t, result.Content, 1)
	return result.Content[0].(*mcp.TextContent).Text, result.IsError
}

// panics is a history whose every method panics.
type panics struct{ agentlog.History }

// A panic in a tool call fails that call only. The SDK runs a call in its own goroutine,
// where nothing else recovers it, so it would end the process.
func TestPanicInAToolFailsTheCallOnly(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	dir := t.TempDir()
	client := connect(t, mcpserver.New(&mcpserver.Options{ConsoleURL: consoleURL, Coding: &mcpserver.Coding{
		Path: filepath.Join(dir, "coding.db"), Folder: dir, Histories: []agentlog.History{panics{}},
	}}))

	text, isError := call(t, client, "coding_checkup", nil)
	assert.True(t, isError)
	assert.Equal(t, "Crossrig failed on this request: its log has the details", text)
	assert.Contains(t, log.String(), "nil pointer")
	assert.Contains(t, log.String(), "mcpserver.recoverPanics", "the stack")

	text, isError = call(t, client, "coding_overview", nil)
	assert.False(t, isError, text)
}
