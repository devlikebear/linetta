package provider

import (
	"context"
	"log"
	"os"
	"sync"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

// What is left of the writer's subscription, for the gauge in the agent panel
// and in Settings. Three providers have one, and each tells it its own way:
// Claude Code and Antigravity answer when their CLI is asked, and Codex says it
// on every reply and at no other time. None of the questions costs tokens.
//
// All of it is best effort. A gauge is not worth an error on screen, so
// whatever cannot be read comes back as no limits, and the app shows nothing.

const (
	// quotaTTL is how long a CLI's answer stands when nobody asks for a newer
	// one, and quotaRefreshTTL when somebody does. Asking starts a process,
	// up to four seconds for agy, so even a refresh is not taken literally.
	quotaTTL        = 5 * time.Minute
	quotaRefreshTTL = 15 * time.Second
	// quotaFailureTTL is how long a failed read is not tried again.
	quotaFailureTTL = time.Minute
	quotaTimeout    = 15 * time.Second
)

// Quota is one provider's limits as last read. No Limits means they are not
// known, or that the provider has none.
type Quota struct {
	Provider  string
	Limits    []llm.SubscriptionLimit
	CheckedAt time.Time
}

// Seams for tests.
var (
	quotaNow         = time.Now
	readClaudeLimits = llm.ReadClaudeCodeLimits
	readAgyLimits    = llm.ReadAntigravityLimits
)

// Quota returns what is left of id's subscription ("" = active). refresh asks
// for a newer answer than the cache would otherwise give.
//
// Only a provider the writer has consented to is asked: a gauge draws itself,
// and that alone must not start a CLI they have not agreed to use.
func (s *Source) Quota(ctx context.Context, id string, refresh bool) Quota {
	r, err := s.Resolve(id)
	if err != nil || !r.Configured() || !r.Consented() {
		return Quota{Provider: r.ID}
	}
	q := Quota{Provider: r.ID}
	switch r.ID {
	case settings.ProviderOpenAICodex:
		q.Limits, q.CheckedAt = s.codexQuota.get(r.CodexHome)
	case settings.ProviderClaudeCode:
		q.Limits, q.CheckedAt = s.cliQuotas.get(ctx, r, refresh, func(ctx context.Context) ([]llm.SubscriptionLimit, error) {
			pointLLMAt(claudeCodeCLIPathEnv, r.CLIPath)
			return readClaudeLimits(ctx, r.WorkDir)
		})
	case settings.ProviderAntigravity:
		q.Limits, q.CheckedAt = s.cliQuotas.get(ctx, r, refresh, func(ctx context.Context) ([]llm.SubscriptionLimit, error) {
			pointLLMAt(antigravityCLIPathEnv, r.CLIPath)
			return readAgyLimits(ctx, r.WorkDir)
		})
	}
	q.Limits = currentLimits(q.Limits, quotaNow())
	if len(q.Limits) == 0 {
		q.CheckedAt = time.Time{}
	}
	return q
}

// currentLimits drops the limits that have reset since they were read: what is
// left of the new window is not known.
func currentLimits(limits []llm.SubscriptionLimit, now time.Time) []llm.SubscriptionLimit {
	var out []llm.SubscriptionLimit
	for _, l := range limits {
		if l.ResetsAt.IsZero() || l.ResetsAt.After(now) {
			out = append(out, l)
		}
	}
	return out
}

// codexQuota holds what the last Codex reply said. It lives on the Source
// because a client lives for one turn. home ties it to a login.
type codexQuota struct {
	mu     sync.Mutex
	home   string
	limits []llm.SubscriptionLimit
	at     time.Time
}

func (c *codexQuota) get(home string) ([]llm.SubscriptionLimit, time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.home != home {
		return nil, time.Time{}
	}
	return c.limits, c.at
}

func (c *codexQuota) put(home string, limits []llm.SubscriptionLimit, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.home, c.limits, c.at = home, limits, at
}

// ForgetCodexQuota drops the limits of a login that is going away; the next
// one may be another account.
func (s *Source) ForgetCodexQuota() { s.codexQuota.put("", nil, time.Time{}) }

// watchCodexQuota keeps the limits every reply to a Codex client reports. A
// client that cannot report any, like a test's, is left alone.
func (s *Source) watchCodexQuota(c llm.Client, r Resolved) {
	if r.ID != settings.ProviderOpenAICodex {
		return
	}
	watched, ok := c.(interface {
		SetRateLimitObserver(func(llm.CodexRateLimitSnapshot))
	})
	if !ok {
		return
	}
	watched.SetRateLimitObserver(func(snap llm.CodexRateLimitSnapshot) {
		// Not every reply carries the windows; one that does not says
		// nothing about the last one that did.
		if limits := snap.Limits(); len(limits) > 0 {
			s.codexQuota.put(r.CodexHome, limits, snap.CapturedAt)
		}
	})
}

// cliQuotas caches the CLIs' answers, one entry per provider.
type cliQuotas struct {
	mu      sync.Mutex
	entries map[string]*cliQuota
}

type cliQuota struct {
	mu      sync.Mutex // held while the CLI runs, so callers share one answer
	limits  []llm.SubscriptionLimit
	readAt  time.Time
	expires time.Time
	cliPath string
}

func (c *cliQuotas) get(ctx context.Context, r Resolved, refresh bool, read func(context.Context) ([]llm.SubscriptionLimit, error)) ([]llm.SubscriptionLimit, time.Time) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]*cliQuota{}
	}
	e := c.entries[r.ID]
	if e == nil {
		e = &cliQuota{}
		c.entries[r.ID] = e
	}
	c.mu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	now := quotaNow()
	if e.cliPath == r.CLIPath && now.Before(e.expires) && (!refresh || now.Sub(e.readAt) < quotaRefreshTTL) {
		return e.limits, e.readAt
	}
	if r.WorkDir != "" {
		_ = os.MkdirAll(r.WorkDir, 0o700) // a missing one fails the read below
	}
	readCtx, cancel := context.WithTimeout(ctx, quotaTimeout)
	defer cancel()
	limits, err := read(readCtx)
	if ctx.Err() != nil {
		return nil, time.Time{} // the caller left; that is no answer to keep
	}
	ttl := quotaTTL
	if err != nil {
		log.Printf("provider: reading what is left of %s failed: %v", r.ID, err)
		limits, ttl = nil, quotaFailureTTL
	}
	now = quotaNow()
	e.limits, e.readAt, e.expires, e.cliPath = limits, now, now.Add(ttl), r.CLIPath
	return e.limits, e.readAt
}
