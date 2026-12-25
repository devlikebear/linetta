//go:build integration && !mas && !mobile

package provider

import (
	"context"
	"os"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/llm"
)

// Asks the real CLIs, signed in on this machine. It costs no tokens. Run it
// when a release of either changes its answer:
//
//	LINETTA_LIVE_QUOTA=1 go test -tags integration -run TestQuotaLive -v ./internal/provider
func TestQuotaLive(t *testing.T) {
	if os.Getenv("LINETTA_LIVE_QUOTA") != "1" {
		t.Skip("set LINETTA_LIVE_QUOTA=1 to ask the real claude and agy")
	}
	for name, read := range map[string]func(context.Context, string) ([]llm.SubscriptionLimit, error){
		"claude": llm.ReadClaudeCodeLimits, "agy": llm.ReadAntigravityLimits,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), quotaTimeout)
			defer cancel()
			limits, err := read(ctx, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			windows := map[int]bool{}
			for _, l := range limits {
				t.Logf("%+v", l)
				windows[l.WindowMinutes] = true
			}
			if !windows[llm.FiveHourWindowMinutes] || !windows[llm.WeeklyWindowMinutes] {
				t.Errorf("limits = %+v, want a five-hour and a weekly one", limits)
			}
		})
	}
}
