// Package mcpserver answers the user's coding agents, such as Claude Code, over the Model Context
// Protocol: `crossrig mcp serve` runs a server on standard input and output.
package mcpserver

import (
	"context"
	"errors"
	"log/slog"
	"runtime/debug"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aryanvijaywargia/crossrig/internal/redact"
)

// ErrInvalidArguments is the error of a call whose arguments the model can correct.
var ErrInvalidArguments = errors.New("invalid arguments")

// Options configure a server.
type Options struct {
	// Coding is what the tools read.
	Coding *Coding
	// ConsoleURL is the address of the Crossrig console, such as http://localhost:8080.
	// The links of the results start with it.
	ConsoleURL string
	// Version is the build version that the server reports.
	Version string
}

type server struct {
	Options
	// redactor lives as long as the server, so a value keeps its placeholder from one
	// result to the next.
	redactor *redact.Redactor
}

// New returns an MCP server for one client, with the tools and prompts about the past sessions of
// coding agents.
func New(opts *Options) *mcp.Server {
	s := &server{Options: *opts, redactor: redact.New()}
	m := mcp.NewServer(&mcp.Implementation{Name: "crossrig", Title: "Crossrig", Version: opts.Version}, &mcp.ServerOptions{
		Instructions: s.codingInstructions(),
		// The tools and prompts never change, so a client has nothing to listen for.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}, Prompts: &mcp.PromptCapabilities{}},
	})
	m.AddReceivingMiddleware(recoverPanics)
	s.addCodingTools(m)
	for i := range codingPrompts {
		m.AddPrompt(&codingPrompts[i].Prompt, codingPrompts[i].get)
	}
	return m
}

// recoverPanics turns a panic in a request into an error of that request and logs the
// stack. The SDK runs a request in a goroutine of its own, where a panic would end the
// process.
func recoverPanics(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (result mcp.Result, err error) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			slog.ErrorContext(ctx, "panic in an MCP request", "method", method, "panic", p, "stack", string(debug.Stack()))
			result, err = nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "Crossrig failed on this request: its log has the details"}
			if method == "tools/call" {
				failed := &mcp.CallToolResult{}
				failed.SetError(err)
				result, err = failed, nil
			}
		}()
		return next(ctx, method, req)
	}
}
