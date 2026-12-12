package provider

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

// Status is what the settings pane shows per provider. It never carries a
// secret: Configured says a key or login exists, not what it is.
type Status struct {
	ID         string `json:"id"`
	Auth       string `json:"auth"` // "oauth" | "api_key" | "cli" | "works"
	Active     bool   `json:"active"`
	Configured bool   `json:"configured"`
	Consented  bool   `json:"consented"`
	Model      string `json:"model,omitempty"`
	// PassModel is the model the agent's background passes use, "" for the
	// same as Model.
	PassModel string `json:"pass_model,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	// CLIPath is where the Claude Code or Antigravity CLI was found, for the pane to show;
	// empty when it was not. Set only for "cli" providers.
	CLIPath string `json:"cli_path,omitempty"`
}

// testTimeout bounds providers.test; a hung endpoint must not hang the pane.
const testTimeout = 30 * time.Second

// testPrompt is the one line providers.test sends. No manuscript text — but
// it still goes through Client, so it still needs consent.
const testPrompt = "Reply with the single word OK."

func authKind(id string) string {
	switch id {
	case settings.ProviderOpenAICodex:
		return "oauth"
	case settings.ProviderClaudeCode, settings.ProviderAntigravity:
		return "cli"
	case settings.ProviderLinettaTrial:
		return "works"
	}
	return "api_key"
}

// List describes every provider this build offers, in whitelist order.
func (s *Source) List() []Status {
	active := s.settings.ActiveProvider()
	out := make([]Status, 0, len(settings.ValidProviders()))
	for _, id := range settings.ValidProviders() {
		r, err := s.Resolve(id)
		if err != nil {
			// Unreachable today: Resolve only rejects an id outside
			// ValidProviders, and that is exactly what this loop walks. Kept
			// as an append rather than a `continue` so the invariant "one row
			// per whitelisted provider" holds even if Resolve grows a second
			// failure mode — a dropped row would leave the settings pane
			// silently missing a provider, which is harder to notice than a
			// row that reads as unconfigured.
			out = append(out, Status{ID: id, Auth: authKind(id), Active: id == active})
			continue
		}
		out = append(out, Status{
			ID:         id,
			Auth:       authKind(id),
			Active:     id == active,
			Configured: r.Configured(),
			Consented:  r.Consented(),
			Model:      r.Model,
			PassModel:  r.PassModel,
			BaseURL:    r.BaseURL,
			CLIPath:    r.CLIPath,
		})
	}
	return out
}

// ListModels asks the provider for its model ids. It needs a credential but
// not consent: no manuscript text is involved, and the pane lists models
// before the writer has read the consent sentence.
func (s *Source) ListModels(ctx context.Context, id string) ([]string, error) {
	r, err := s.Resolve(id)
	if err != nil {
		return nil, err
	}
	if !r.Configured() {
		return nil, &rpc.ReasonError{
			Reason: rpc.ReasonProviderNotConfigured,
			Err:    fmt.Errorf("%s: no credential", r.ID),
		}
	}
	if r.ID == settings.ProviderClaudeCode {
		return s.claudeCodeModels(ctx, r.Model), nil
	}
	if r.ID == settings.ProviderAntigravity {
		return s.antigravityModels(ctx, r)
	}
	if r.ID == settings.ProviderLinettaTrial {
		// The site picks the model. Asking it would be one more request
		// against the writer's trial for an answer that cannot change.
		return []string{TrialModel}, nil
	}
	models, err := s.fetcher.FetchModels(ctx, Options(r))
	if err != nil {
		return nil, Classify(r.ID, err)
	}
	if r.ID == settings.ProviderOpenAICodex {
		// Before the sort: the backend's order is what picks the default.
		s.codexCache.put(r.CodexHome, models, time.Now())
	}
	sort.Strings(models)
	return models, nil
}

// Test sends one short prompt through a real client. It runs through Client
// on purpose: even the connection test sends nothing before consent.
func (s *Source) Test(ctx context.Context, id string) error {
	c, r, err := s.Client(ctx, id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	if _, err := c.Ask(ctx, testPrompt); err != nil {
		return Classify(r.ID, err)
	}
	return nil
}
