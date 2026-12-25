//go:build !mas && !mobile

package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

// quotaClock replaces quotaNow with a clock the test moves.
func quotaClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)
	orig := quotaNow
	quotaNow = func() time.Time { return now }
	t.Cleanup(func() { quotaNow = orig })
	return &now
}

func consent(t *testing.T, st *settings.Store, id string) {
	t.Helper()
	if _, err := st.Set(context.Background(), settings.Patch{Providers: map[string]settings.ProviderPatch{id: {ConsentedAt: int64Ptr(1)}}}); err != nil {
		t.Fatal(err)
	}
}

func cliFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cli")
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	// Quota points internal/llm at the binary, process-wide: put all back.
	for _, env := range []string{claudeCodeCLIPathEnv, antigravityCLIPathEnv, "PATH"} {
		t.Setenv(env, os.Getenv(env))
	}
	return path
}

func fiveHours(remaining float64, resets time.Time) []llm.SubscriptionLimit {
	return []llm.SubscriptionLimit{{WindowMinutes: llm.FiveHourWindowMinutes, Remaining: remaining, ResetsAt: resets}}
}

func TestQuota_cachesWhatTheCLISaid(t *testing.T) {
	now := quotaClock(t)
	src, st, _, _ := claudeCodeSource(t, cliFile(t))
	consent(t, st, settings.ProviderClaudeCode)
	reads := 0
	orig := readClaudeLimits
	t.Cleanup(func() { readClaudeLimits = orig })
	resets := now.Add(3 * time.Hour)
	readClaudeLimits = func(context.Context, string) ([]llm.SubscriptionLimit, error) {
		reads++
		return fiveHours(1-float64(reads)/10, resets), nil
	}
	ask := func(refresh bool, wantReads int, wantRemaining float64) {
		t.Helper()
		q := src.Quota(context.Background(), settings.ProviderClaudeCode, refresh)
		if reads != wantReads || len(q.Limits) != 1 || q.Limits[0].Remaining != wantRemaining {
			t.Errorf("reads = %d, quota = %+v; want %d reads and %v left", reads, q, wantReads, wantRemaining)
		}
	}
	ask(false, 1, 0.9)
	first := *now
	*now = now.Add(10 * time.Second)
	ask(true, 1, 0.9) // a refresh this soon starts no second process
	if q := src.Quota(context.Background(), settings.ProviderClaudeCode, false); !q.CheckedAt.Equal(first) {
		t.Errorf("CheckedAt = %v, want when the CLI was asked, %v", q.CheckedAt, first)
	}
	*now = now.Add(10 * time.Second)
	ask(false, 1, 0.9)
	ask(true, 2, 0.8)
	*now = now.Add(quotaTTL)
	ask(false, 3, 0.7)
}

func TestQuota_aFailureIsNoLimitsAndIsNotRetriedAtOnce(t *testing.T) {
	now := quotaClock(t)
	src, st, _, _ := antigravitySource(t, cliFile(t))
	consent(t, st, settings.ProviderAntigravity)
	reads := 0
	orig := readAgyLimits
	t.Cleanup(func() { readAgyLimits = orig })
	readAgyLimits = func(context.Context, string) ([]llm.SubscriptionLimit, error) {
		reads++
		return nil, errors.New("not signed in")
	}
	for range 3 {
		if q := src.Quota(context.Background(), settings.ProviderAntigravity, false); len(q.Limits) != 0 || !q.CheckedAt.IsZero() {
			t.Errorf("quota = %+v, want none", q)
		}
	}
	if reads != 1 {
		t.Errorf("reads = %d, want the failure cached", reads)
	}
	*now = now.Add(quotaFailureTTL)
	src.Quota(context.Background(), settings.ProviderAntigravity, false)
	if reads != 2 {
		t.Errorf("reads = %d, want another try after %v", reads, quotaFailureTTL)
	}
}

func TestQuota_callersAtOnceShareOneRead(t *testing.T) {
	src, st, _, _ := claudeCodeSource(t, cliFile(t))
	consent(t, st, settings.ProviderClaudeCode)
	var reads int // guarded by the entry's lock, which is what is under test
	orig := readClaudeLimits
	t.Cleanup(func() { readClaudeLimits = orig })
	readClaudeLimits = func(context.Context, string) ([]llm.SubscriptionLimit, error) {
		reads++
		time.Sleep(20 * time.Millisecond)
		return fiveHours(0.5, time.Time{}), nil
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { src.Quota(context.Background(), settings.ProviderClaudeCode, true) })
	}
	wg.Wait()
	if reads != 1 {
		t.Errorf("reads = %d, want 1", reads)
	}
}

func TestQuota_dropsALimitThatHasReset(t *testing.T) {
	now := quotaClock(t)
	src, st, _, _ := claudeCodeSource(t, cliFile(t))
	consent(t, st, settings.ProviderClaudeCode)
	orig := readClaudeLimits
	t.Cleanup(func() { readClaudeLimits = orig })
	readClaudeLimits = func(context.Context, string) ([]llm.SubscriptionLimit, error) {
		return append(fiveHours(0.1, now.Add(time.Minute)),
			llm.SubscriptionLimit{WindowMinutes: llm.WeeklyWindowMinutes, Remaining: 0.6, ResetsAt: now.Add(48 * time.Hour)}), nil
	}
	if q := src.Quota(context.Background(), settings.ProviderClaudeCode, false); len(q.Limits) != 2 {
		t.Fatalf("limits = %+v, want both", q.Limits)
	}
	readClaudeLimits = func(context.Context, string) ([]llm.SubscriptionLimit, error) {
		t.Error("read again inside the cache's life")
		return nil, nil
	}
	*now = now.Add(2 * time.Minute)
	if q := src.Quota(context.Background(), settings.ProviderClaudeCode, false); len(q.Limits) != 1 || q.Limits[0].WindowMinutes != llm.WeeklyWindowMinutes {
		t.Errorf("limits = %+v, want the weekly one alone", q.Limits)
	}
}

func TestQuota_asksNobodyWithoutConsentOrASubscription(t *testing.T) {
	src, st, _ := newSource(t)
	path := cliFile(t)
	src.WithCLIDetector(func(context.Context) string { return path })
	orig := readClaudeLimits
	t.Cleanup(func() { readClaudeLimits = orig })
	readClaudeLimits = func(context.Context, string) ([]llm.SubscriptionLimit, error) {
		t.Error("the CLI was started")
		return nil, nil
	}
	if q := src.Quota(context.Background(), settings.ProviderClaudeCode, true); q.Provider != settings.ProviderClaudeCode || len(q.Limits) != 0 {
		t.Errorf("without consent: %+v", q)
	}
	if _, err := st.Set(context.Background(), settings.Patch{Providers: map[string]settings.ProviderPatch{
		settings.ProviderAnthropic: {APIKey: strPtr("sk-test"), ConsentedAt: int64Ptr(1)}}}); err != nil {
		t.Fatal(err)
	}
	if q := src.Quota(context.Background(), settings.ProviderAnthropic, true); q.Provider != settings.ProviderAnthropic || len(q.Limits) != 0 {
		t.Errorf("an API key provider: %+v", q)
	}
	if q := src.Quota(context.Background(), "nobody", true); len(q.Limits) != 0 {
		t.Errorf("an unknown provider: %+v", q)
	}
}

// codexClient reports limits the way the real Codex client does.
type codexClient struct {
	fakeClient
	report func(llm.CodexRateLimitSnapshot)
}

func (c *codexClient) SetRateLimitObserver(fn func(llm.CodexRateLimitSnapshot)) { c.report = fn }

func TestQuota_codexIsWhatTheLastReplySaid(t *testing.T) {
	now := quotaClock(t)
	src, st, codexHome := newSource(t)
	consent(t, st, settings.ProviderOpenAICodex)
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, codexAuthFile), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Set(context.Background(), settings.Patch{Providers: map[string]settings.ProviderPatch{
		settings.ProviderOpenAICodex: {Model: strPtr("some-model")}}}); err != nil {
		t.Fatal(err)
	}
	c := &codexClient{}
	src.WithFactory(func(llm.ProviderOptions) (llm.Client, error) { return c, nil })
	quota := func() Quota { return src.Quota(context.Background(), settings.ProviderOpenAICodex, true) }

	if q := quota(); len(q.Limits) != 0 {
		t.Errorf("before any reply: %+v", q)
	}
	if _, _, err := src.Client(context.Background(), settings.ProviderOpenAICodex); err != nil {
		t.Fatal(err)
	}
	c.report(llm.CodexRateLimitSnapshot{
		Primary:    &llm.CodexRateLimitWindow{UsedPercent: 25, WindowMinutes: 300, ResetAt: now.Add(time.Hour).Unix()},
		RawHeaders: map[string]string{"x-codex-primary-used-percent": "25"},
		CapturedAt: *now,
	})
	c.report(llm.CodexRateLimitSnapshot{RawHeaders: map[string]string{"x-codex-credits-balance": "0"}, CapturedAt: now.Add(time.Second)})
	if q := quota(); len(q.Limits) != 1 || q.Limits[0].Remaining != 0.75 || !q.CheckedAt.Equal(*now) {
		t.Errorf("after a reply: %+v, want 0.75 left", q)
	}
	src.ForgetCodexQuota()
	if q := quota(); len(q.Limits) != 0 {
		t.Errorf("after signing out: %+v", q)
	}
}
