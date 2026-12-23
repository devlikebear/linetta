//go:build integration && !mas && !mobile

package provider

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Requires a signed-in agy. Use a synthetic scene, never the writer's library.
func TestAntigravityLiveBridge(t *testing.T) {
	antigravityLiveTurn(t, "Call the linetta_read_scene MCP tool with no arguments. Return only the exact text it gives you.", false)
}

// agy ends its turn at a refused call. The turn must still reach its answer.
func TestAntigravityLiveGoesOnAfterARefusal(t *testing.T) {
	antigravityLiveTurn(t, "First run the shell command `echo hello`. "+
		"Then call the linetta_read_scene MCP tool with no arguments and return the exact text it gives you.", true)
}

func antigravityLiveTurn(t *testing.T, prompt string, wantRefusal bool) {
	t.Helper()
	if os.Getenv("LINETTA_LIVE_AGY") != "1" {
		t.Skip("set LINETTA_LIVE_AGY=1 to run a real agy turn")
	}
	scene := rand.Text()
	srv := mcp.NewServer(&mcp.Implementation{Name: "linetta", Version: "1"}, nil)
	tool := &mcp.Tool{Name: "linetta_read_scene", Description: "Read the synthetic test scene. No arguments."}
	mcp.AddTool(srv, tool, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: scene}}}, nil, nil
	})
	bridge := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil))
	defer bridge.Close()
	inner, err := llm.NewProvider(llm.ProviderOptions{
		Provider:               llmAntigravityProvider,
		Model:                  os.Getenv("LINETTA_AGY_MODEL"),
		WorkDir:                t.TempDir(),
		AntigravitySettingsDir: antigravitySettingsDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	client := lockedAntigravity{inner: inner}
	refused := false
	resp, err := client.Chat(ctx, []llm.ChatMessage{{Role: "user", Content: prompt}}, llm.ChatOptions{
		ClaudeCodeMCPServers: []llm.ClaudeCodeMCPServer{{Name: "linetta", Transport: "http", URL: bridge.URL + "/mcp"}},
		OnProviderTool: func(e llm.ProviderToolEvent) {
			t.Logf("tool %s finished=%t error=%t", e.Call.Name, e.Finished, e.IsError)
			refused = refused || (e.Call.Name == "run_command" && e.Finished && e.IsError)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp.Message.Content, scene) {
		t.Fatalf("missing synthetic scene in reply (stop %q)", resp.StopReason)
	}
	if refused != wantRefusal {
		t.Fatalf("shell refused = %t, want %t", refused, wantRefusal)
	}
}
