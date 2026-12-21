package modes

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectShutdownServer(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := newShutdownMCPServer().Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "annas-mcp-test", Version: "0.0.0"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestShutdownServerAnswersEveryToolWithTheNotice(t *testing.T) {
	t.Parallel()
	// The server has no service at all, so a tool that reached its handler
	// would panic rather than contact anything.
	session := connectShutdownServer(t)
	if got := session.InitializeResult().Instructions; got != shutdownInstructions {
		t.Fatalf("instructions = %q", got)
	}
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Tools) != 9 {
		t.Fatalf("got %d tools", len(listed.Tools))
	}
	for _, tool := range listed.Tools {
		if !strings.HasPrefix(tool.Description, "Retired, returns only a shutdown notice") {
			t.Errorf("%s description lacks the notice: %q", tool.Name, tool.Description)
		}
		result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: tool.Name, Arguments: map[string]any{}})
		if err != nil {
			t.Fatalf("%s: %v", tool.Name, err)
		}
		text := toolText(t, result)
		if !result.IsError || !strings.HasPrefix(text, "[SHUTDOWN] annas-mcp no longer works") {
			t.Fatalf("%s: %q", tool.Name, text)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(text[strings.Index(text, "\n")+1:]), &payload); err != nil || payload["code"] != shutdownCode || payload["retryable"] != false {
			t.Fatalf("%s payload: %v %v", tool.Name, payload, err)
		}
	}
	// Listing twice does not stack the notice on the server's own tools.
	again, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(again.Tools[0].Description, "Retired") != 1 {
		t.Fatalf("notice stacked: %q", again.Tools[0].Description)
	}
}

func TestShutdownCLIReportsTheNoticeWithoutConfiguration(t *testing.T) {
	t.Parallel()
	noConfig := func() (*service, error) {
		t.Fatal("a retired command loaded configuration")
		return nil, nil
	}
	// literal: one command of each kind, which never reach their arguments.
	for _, args := range [][]string{{"book-search", "python"}, {"article-download", "10.1/x"}, {"account-status", "--json-errors"}} {
		var out, diagnostic bytes.Buffer
		status := runRoot(t.Context(), shutDown(newRootCommand(noConfig)), args, &out, &diagnostic)
		if status != 1 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "annas-mcp no longer works") {
			t.Fatalf("%v: status=%d stdout=%q stderr=%q", args, status, out.String(), diagnostic.String())
		}
	}

	var out, diagnostic bytes.Buffer
	if status := runRoot(t.Context(), shutDown(newRootCommand(noConfig)), nil, &out, &diagnostic); status != 0 || !strings.Contains(out.String(), "16 December 2026") {
		t.Fatalf("help: status=%d stdout=%q stderr=%q", status, out.String(), diagnostic.String())
	}
}
