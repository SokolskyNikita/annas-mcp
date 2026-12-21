package modes

import (
	"context"
	"encoding/json"
	"time"

	"github.com/SokolskyNikita/annas-mcp/anna"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// Anna's Archive shut down on 16 December 2026. Its mirrors serve only a
// notice saying the team was locked out of its servers, and every other
// path, the members' fast download API included, answers 404. RunCLI
// therefore wraps the commands so that every MCP tool and CLI command
// reports the shutdown without contacting any server. The implementation
// below the gate is kept, and still tested, in case the archive returns.

const shutdownCode = "SHUTDOWN"

const shutdownMessage = "annas-mcp no longer works. Anna's Archive shut down on 16 December 2026: " +
	"its team says an apparent enforcement action locked it out of its servers, and search, record details " +
	"and downloads are gone for everyone, paying members included. No other site is an official replacement. " +
	"This call contacted no server. Remove annas-mcp from your MCP client's configuration; " +
	"files you already downloaded are unaffected."

const shutdownInstructions = "annas-mcp is retired: Anna's Archive shut down on 16 December 2026. " +
	"Every tool only returns that notice and contacts no server. Do not call these tools to find or " +
	"download anything; tell the user the server can be removed from their MCP client configuration."

// shutdownHelp leads the help text. It avoids the command's name, since the
// npm CLI launcher shows the same help as annas-cli.
const shutdownHelp = "Retired: Anna's Archive shut down on 16 December 2026, and search and downloads are gone for everyone, " +
	"paying members included. Every command except help now only reports the shutdown and contacts no server. " +
	"Remove this tool from your MCP client's configuration and uninstall it; files you already downloaded are unaffected."

func shutdownError() error { return anna.NewError(shutdownCode, shutdownMessage) }

// shutDown makes root report the shutdown: help and version still work, the
// mcp command serves the notice to MCP clients, and every other command
// fails with it before reading any configuration.
func shutDown(root *cobra.Command) *cobra.Command {
	root.Short = "Retired: Anna's Archive shut down on 16 December 2026"
	root.Long = shutdownHelp
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd == root || cmd.Name() == "help" || cmd.Name() == "mcp" {
			return nil
		}
		return shutdownError()
	}
	for _, cmd := range root.Commands() {
		if cmd.Name() == "mcp" {
			cmd.RunE = func(cmd *cobra.Command, _ []string) error {
				return newShutdownMCPServer().Run(cmd.Context(), &mcp.StdioTransport{MaxLineLength: 1 << 20})
			}
		}
	}
	return root
}

// newShutdownMCPServer serves the usual tool list, so clients that still
// have the server configured see the notice instead of a failed start.
func newShutdownMCPServer() *mcp.Server {
	server := newMCPServerWithInstructions(nil, time.Minute, time.Minute, shutdownInstructions)
	server.AddReceivingMiddleware(shutdownGate)
	return server
}

// shutdownGate answers every tool call with the notice, and puts the notice
// in front of every tool description.
func shutdownGate(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/call" {
			return shutdownToolResult(), nil
		}
		result, err := next(ctx, method, req)
		if err != nil {
			return result, err
		}
		if r, ok := result.(*mcp.ListToolsResult); ok {
			// The listed tools are the server's own; change copies.
			tools := make([]*mcp.Tool, len(r.Tools))
			for i, listed := range r.Tools {
				copied := *listed
				copied.Description = "Retired, returns only a shutdown notice: Anna's Archive shut down on 16 December 2026. " + listed.Description
				tools[i] = &copied
			}
			r.Tools = tools
		}
		return result, nil
	}
}

func shutdownToolResult() *mcp.CallToolResult {
	err := shutdownError()
	payload := map[string]any{"code": shutdownCode, "message": shutdownMessage, "retryable": false}
	encoded, _ := json.Marshal(payload)
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: codedError(err) + "\n" + string(encoded)}},
	}
}
