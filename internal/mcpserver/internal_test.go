package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A panic in a request that is not a tool call, such as prompts/get, becomes a JSON-RPC
// error.
func TestRecoverPanicsInAPrompt(t *testing.T) {
	handler := recoverPanics(func(context.Context, string, mcp.Request) (mcp.Result, error) { panic("boom") })
	result, err := handler(context.Background(), "prompts/get", nil)
	assert.Nil(t, result)
	var rpcErr *jsonrpc.Error
	require.ErrorAs(t, err, &rpcErr)
	assert.EqualValues(t, jsonrpc.CodeInternalError, rpcErr.Code)
}
