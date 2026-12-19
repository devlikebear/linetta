package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/llm/internal/auth"
	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

// Stand-ins for what a writer sends and what the model writes back. Neither
// may ever reach the log, at any level.
const (
	promptMarker    = "MANUSCRIPT-PROMPT-MARKER"
	answerMarker    = "MANUSCRIPT-ANSWER-MARKER"
	reasoningMarker = "MANUSCRIPT-REASONING-MARKER"
)

// captureLog points the global logger at a buffer with no level set, which is
// how the engine runs, and restores it when the test ends.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := zlog.Logger
	zlog.Logger = zerolog.New(&buf)
	t.Cleanup(func() { zlog.Logger = prev })
	return &buf
}

func requireMetadataOnly(t *testing.T, logged string, wantMessages ...string) {
	t.Helper()
	for _, marker := range []string{promptMarker, answerMarker, reasoningMarker} {
		if strings.Contains(logged, marker) {
			t.Errorf("body text %s reached the log:\n%s", marker, logged)
		}
	}
	for _, msg := range wantMessages {
		if !strings.Contains(logged, `"message":"`+msg+`"`) {
			t.Errorf("expected a %q log line, got:\n%s", msg, logged)
		}
	}
}

func TestPayloadLogs_KeepMetadata(t *testing.T) {
	body := `{"text":"` + promptMarker + `"}`
	for _, tc := range []struct {
		name string
		log  func()
		want map[string]any
	}{
		{"request", func() { logLLMRequestPayload("openai", []byte(body)) },
			map[string]any{"level": "debug", "provider": "openai", "payload_len": float64(len(body)), "message": "llm request payload"}},
		{"response", func() { logLLMResponsePayload("openai", 429, body) },
			map[string]any{"level": "debug", "provider": "openai", "status": float64(429), "payload_len": float64(len(body)), "message": "llm response payload"}},
		{"stream", func() { logLLMStreamPayload("openai", body) },
			map[string]any{"level": "debug", "provider": "openai", "payload_len": float64(len(body)), "message": "llm stream payload"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := captureLog(t)
			tc.log()
			var got map[string]any
			if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
				t.Fatalf("decode log line %q: %v", buf.String(), err)
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Fatalf("log line = %v, want %v", got, tc.want)
			}
		})
	}
}

// Each client is driven through a real HTTP round trip, so a body logged
// anywhere on the way, not only by the helpers above, fails here.
func TestChat_KeepsBodiesOutOfLog(t *testing.T) {
	anthropic := func(url string) (Client, error) {
		return NewAnthropicClient(url, "k", "claude-3-5-haiku-latest", 0)
	}
	openAI := func(url string) (Client, error) {
		return NewOpenAIClient(url, "k", "gpt-test")
	}
	gemini := func(url string) (Client, error) {
		return NewGeminiNativeClient(url+"/v1beta", "k", "gemini-test")
	}
	codex := func(url string) (Client, error) {
		cred := auth.CodexCredential{AccessToken: "tok"}
		return newOpenAICodexClientWithConfig(url, "gpt-test", "oauth", "openai-codex", "", DefaultClientConfig(),
			func() (auth.CodexCredential, error) { return cred, nil },
			func(context.Context, auth.CodexCredential) (auth.CodexCredential, error) { return cred, nil })
	}

	const response, stream, delta, reasoning = "llm response payload", "llm stream payload", "llm stream delta", "llm stream reasoning delta"
	for _, tc := range []struct {
		name      string
		newClient func(url string) (Client, error)
		status    int
		body      string
		streaming bool
		wantErr   bool
		wantLogs  []string
	}{
		{
			name: "anthropic response", newClient: anthropic,
			body:     `{"content":[{"type":"thinking","thinking":"` + reasoningMarker + `","signature":"s"},{"type":"text","text":"` + answerMarker + `"}],"stop_reason":"end_turn"}`,
			wantLogs: []string{response},
		},
		{
			name: "anthropic stream", newClient: anthropic, streaming: true,
			body: sseBody(
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"`+reasoningMarker+`"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"`+reasoningMarker+`"}}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"`+answerMarker+`"}}`,
				`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"`+answerMarker+`"}}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
				`{"type":"message_stop"}`),
			wantLogs: []string{stream, delta, reasoning},
		},
		{
			name: "openai-compatible response", newClient: openAI,
			body:     `{"choices":[{"message":{"content":"` + answerMarker + `","reasoning_content":"` + reasoningMarker + `"},"finish_reason":"stop"}]}`,
			wantLogs: []string{response},
		},
		{
			name: "openai-compatible stream", newClient: openAI, streaming: true,
			body: sseBody(
				`{"choices":[{"delta":{"reasoning_content":"`+reasoningMarker+`"}}]}`,
				`{"choices":[{"delta":{"content":"`+answerMarker+`"}}]}`,
				`{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
				`[DONE]`),
			wantLogs: []string{stream, delta, reasoning},
		},
		{
			name: "gemini response", newClient: gemini,
			body:     `{"candidates":[{"content":{"role":"model","parts":[{"text":"` + answerMarker + `"}]},"finishReason":"STOP"}]}`,
			wantLogs: []string{response},
		},
		{
			name: "gemini stream", newClient: gemini, streaming: true,
			body:     sseBody(`{"candidates":[{"content":{"role":"model","parts":[{"text":"` + answerMarker + `"}]},"finishReason":"STOP"}]}`),
			wantLogs: []string{stream, delta},
		},
		{
			name: "codex stream", newClient: codex, streaming: true,
			body: sseBody(
				`{"type":"response.output_text.delta","delta":"`+answerMarker+`"}`,
				`{"type":"response.completed","response":{"status":"completed","usage":{}}}`,
				`[DONE]`),
			wantLogs: []string{stream},
		},
		{
			// A provider may quote the request back when it rejects it.
			name: "error response", newClient: openAI, status: http.StatusBadRequest, wantErr: true,
			body:     `{"error":{"message":"bad input: ` + promptMarker + `"}}`,
			wantLogs: []string{response},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet { // Gemini's model preflight
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"name":"models/gemini-test","supportedGenerationMethods":["generateContent"]}`))
					return
				}
				if tc.streaming {
					w.Header().Set("Content-Type", "text/event-stream")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				if tc.status != 0 {
					w.WriteHeader(tc.status)
				}
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			client, err := tc.newClient(srv.URL)
			if err != nil {
				t.Fatalf("new client: %v", err)
			}
			opts := ChatOptions{}
			if tc.streaming {
				opts.OnDelta = func(string) {}
				opts.OnReasoningDelta = func(string) {}
			}

			buf := captureLog(t)
			resp, err := client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: promptMarker}}, opts)
			if (err != nil) != tc.wantErr {
				t.Fatalf("chat error = %v, want error %v", err, tc.wantErr)
			}
			if !tc.wantErr && !strings.Contains(resp.Message.Content, answerMarker) {
				t.Fatalf("answer did not go through the client: %+v", resp.Message)
			}
			requireMetadataOnly(t, buf.String(), append([]string{"llm request payload"}, tc.wantLogs...)...)
		})
	}
}

// sseBody frames events the way providers do: a typed event is announced by
// an event line, which the Anthropic client dispatches on.
func sseBody(events ...string) string {
	var b strings.Builder
	for _, event := range events {
		var typed struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(event), &typed) == nil && typed.Type != "" {
			b.WriteString("event: " + typed.Type + "\n")
		}
		b.WriteString("data: " + event + "\n\n")
	}
	return b.String()
}
