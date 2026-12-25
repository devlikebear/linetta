//go:build !mobile

package engineapp

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/agenttest"
)

type quotaAnswer struct {
	Provider  string `json:"provider"`
	CheckedAt int64  `json:"checked_at"`
	Limits    []struct {
		WindowMinutes int     `json:"window_minutes"`
		Remaining     float64 `json:"remaining"`
		ResetsAt      int64   `json:"resets_at"`
		Spent         *int64  `json:"spent"`
	} `json:"limits"`
}

func quotaOf(t *testing.T, app *App, params string) quotaAnswer {
	t.Helper()
	raw, rpcErr := call(t, app, "providers.quota", params)
	if rpcErr != nil {
		t.Fatalf("providers.quota: %+v", rpcErr)
	}
	var got quotaAnswer
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	if got.Limits == nil {
		t.Errorf("limits is null in %s, want a list", raw)
	}
	return got
}

// A Codex turn leaves both halves of the gauge behind: the share its reply
// reported, and the tokens the turn itself used in that window.
func TestProvidersQuota_afterACodexTurn(t *testing.T) {
	app := openApp(t)
	projectID, nodeID := seedProjectWithScene(t, app)
	codexHome := filepath.Join(os.Getenv("LINETTA_HOME"), "codex")
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "auth.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, rpcErr := call(t, app, "settings.set",
		`{"provider":"openai-codex","providers":{"openai-codex":{"model":"some-model","consented_at":1700000000000}}}`); rpcErr != nil {
		t.Fatalf("settings.set: %+v", rpcErr)
	}
	if got := quotaOf(t, app, `{}`); got.Provider != "openai-codex" || len(got.Limits) != 0 || got.CheckedAt != 0 {
		t.Errorf("before any reply: %+v, want no limits", got)
	}

	resets := time.Now().Add(2 * time.Hour).Unix()
	app.SetProviderFactoryForTest(agenttest.NewScriptedClientFactory(agenttest.ScriptedTurn{
		Text: "네.", InputTokens: 40, OutputTokens: 6, CodexResetsAt: resets, CodexUsedPercent: 30,
	}))
	changed := app.CaptureNotificationsForTest()
	if _, rpcErr := call(t, app, "agent.run",
		`{"project_id":"`+projectID+`","node_id":"`+nodeID+`","prompt":"안녕"}`); rpcErr != nil {
		t.Fatalf("agent.run: %+v", rpcErr)
	}
	waitForNotification(t, changed, "agent.done")

	got := quotaOf(t, app, `{"provider":"openai-codex","refresh":true}`)
	if len(got.Limits) != 1 || got.CheckedAt == 0 {
		t.Fatalf("after a reply: %+v, want one limit", got)
	}
	l := got.Limits[0]
	if l.WindowMinutes != 300 || math.Abs(l.Remaining-0.7) > 1e-9 || l.ResetsAt != resets*1000 || l.Spent == nil || *l.Spent != 46 {
		t.Errorf("limit = %+v, want 70%% of five hours left and 46 tokens spent", l)
	}

	if _, rpcErr := call(t, app, "codex.logout", ""); rpcErr != nil {
		t.Fatalf("codex.logout: %+v", rpcErr)
	}
	if got := quotaOf(t, app, `{"provider":"openai-codex"}`); len(got.Limits) != 0 {
		t.Errorf("after signing out: %+v, want no limits", got)
	}
}

// A provider without a subscription is an empty list, never an error.
func TestProvidersQuota_anAPIKeyProviderHasNone(t *testing.T) {
	app := openApp(t)
	for _, id := range []string{"anthropic", "openai", "claude-code", "nobody"} {
		if got := quotaOf(t, app, `{"provider":"`+id+`"}`); len(got.Limits) != 0 {
			t.Errorf("%s: %+v, want no limits", id, got)
		}
	}
}
