package engineapp

import (
	"context"
	"encoding/json"

	"github.com/devlikebear/linetta/engine/internal/agentusage"
	"github.com/devlikebear/linetta/engine/internal/illustration"
	"github.com/devlikebear/linetta/engine/internal/provider"
)

// providerService adapts *provider.Source to handlers.ProviderService. The
// handlers see JSON and strings only, so they never link internal/llm.
type providerService struct {
	src   *provider.Source
	usage *agentusage.Repo
	now   func() int64
}

func (p providerService) List(context.Context) (json.RawMessage, error) {
	return json.Marshal(p.src.List())
}

func (p providerService) ListModels(ctx context.Context, id string) ([]string, error) {
	return p.src.ListModels(ctx, id)
}

func (p providerService) Test(ctx context.Context, id string) error {
	return p.src.Test(ctx, id)
}

func (p providerService) UpdateCLI(ctx context.Context) (string, error) {
	return p.src.UpdateCLI(ctx)
}

// quotaPayload is providers.quota on the wire. Times are Unix milliseconds.
type quotaPayload struct {
	Provider  string       `json:"provider"`
	CheckedAt int64        `json:"checked_at"`
	Limits    []quotaLimit `json:"limits"`
}

type quotaLimit struct {
	WindowMinutes int `json:"window_minutes"`
	// Model names the models the limit covers, absent for all of them.
	Model string `json:"model,omitempty"`
	// Remaining is the share left, 0 to 1.
	Remaining float64 `json:"remaining"`
	ResetsAt  int64   `json:"resets_at,omitempty"`
	// Spent is what Linetta's agent used in this window, every kind of token
	// counted. Absent on a limit for some models only: agent_usage has model
	// ids, and the provider's label does not say which of them it means.
	Spent *int64 `json:"spent,omitempty"`
}

func (p providerService) Quota(ctx context.Context, id string, refresh bool) (json.RawMessage, error) {
	q := p.src.Quota(ctx, id, refresh)
	out := quotaPayload{Provider: q.Provider, Limits: []quotaLimit{}}
	if !q.CheckedAt.IsZero() {
		out.CheckedAt = q.CheckedAt.UnixMilli()
	}
	for _, l := range q.Limits {
		limit := quotaLimit{WindowMinutes: l.WindowMinutes, Model: l.Model, Remaining: l.Remaining}
		end := p.now()
		if !l.ResetsAt.IsZero() {
			limit.ResetsAt = l.ResetsAt.UnixMilli()
			end = limit.ResetsAt
		}
		if l.Model == "" {
			spent, err := p.usage.Spent(ctx, q.Provider, end-int64(l.WindowMinutes)*60_000)
			if err != nil {
				return nil, err
			}
			limit.Spent = &spent
		}
		out.Limits = append(out.Limits, limit)
	}
	return json.Marshal(out)
}

type imageProviderService struct {
	src *provider.Source
}

func (p imageProviderService) List(context.Context) (json.RawMessage, error) {
	return json.Marshal(p.src.ImageList())
}

func (p imageProviderService) ListModels(ctx context.Context, id string) ([]string, error) {
	return p.src.ListImageModels(ctx, id)
}

// illustrationPainter hands the illustration service the provider's Draw.
// The two packages share no types so that illustration never links internal/llm.
type illustrationPainter struct {
	src *provider.Source
}

func (p illustrationPainter) Paint(ctx context.Context, req illustration.PaintRequest) (illustration.PaintResult, error) {
	refs := make([]provider.DrawReference, 0, len(req.References))
	for _, ref := range req.References {
		refs = append(refs, provider.DrawReference{MIME: ref.MIME, Data: ref.Data})
	}
	res, err := p.src.Draw(ctx, provider.DrawRequest{Prompt: req.Prompt, References: refs, Aspect: req.Aspect})
	if err != nil {
		return illustration.PaintResult{}, err
	}
	return illustration.PaintResult{Data: res.Data, MIME: res.MIME, RevisedPrompt: res.RevisedPrompt, Provider: res.Provider, Model: res.Model}, nil
}
