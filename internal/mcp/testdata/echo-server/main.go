// echo-server: a tiny MCP stdio server used by internal/mcp tests.
//
// It exposes one tool — "echo" — that returns its arguments as a
// single TextContent block. The server keeps no state.
//
// Build it with `go build -o testdata/echo-server ./testdata/echo-server`
// before running the tests, or let the test build it on demand.
//
// Communication: JSON-RPC over stdin/stdout. The mcp-go SDK does
// the protocol heavy lifting; this program only registers the
// tool and serves until EOF on stdin.
package main

import (
	"context"
	"fmt"
	"os"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func main() {
	srv := server.NewMCPServer("echo-server", "0.0.0", server.WithToolCapabilities(false))

	echoTool := mcp.NewTool("echo",
		mcp.WithDescription("Echoes its arguments back as a single text content block."),
		mcp.WithString("text",
			mcp.Required(),
			mcp.Description("The text to echo back."),
		),
	)

	srv.AddTool(echoTool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		text, err := req.RequireString("text")
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("echo: %s", text)), nil
	})

	if err := server.ServeStdio(srv); err != nil {
		fmt.Fprintln(os.Stderr, "echo-server:", err)
		os.Exit(1)
	}
}
