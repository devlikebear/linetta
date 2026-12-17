package settings

import (
	"context"
	"testing"
)

// The two independent switches for style correction examples: both default on,
// so a deliberate false must survive a restart and an absent key must not read
// as false.
func TestStyleCorrectionSwitches_defaultOnAndSurviveRestart(t *testing.T) {
	t.Setenv("LINETTA_HOME", t.TempDir())
	s, err := NewWithSecretStore(NewMemorySecretStore())
	if err != nil {
		t.Fatal(err)
	}
	if !s.AgentStyleCorrectionsEnabled() || !s.AgentReviewRewriteEnabled() {
		t.Fatal("both switches must default to on")
	}
	if _, err := s.Set(context.Background(), Patch{
		AgentStyleCorrectionsEnabled: boolPtr(false),
		AgentReviewRewriteEnabled:    boolPtr(false),
	}); err != nil {
		t.Fatal(err)
	}
	s2, err := NewWithSecretStore(NewMemorySecretStore())
	if err != nil {
		t.Fatal(err)
	}
	if s2.AgentStyleCorrectionsEnabled() || s2.AgentReviewRewriteEnabled() {
		t.Fatal("a deliberate off was lost on restart")
	}
	if cfg, _ := s2.Get(context.Background()); cfg.AgentStyleCorrectionsEnabled || cfg.AgentReviewRewriteEnabled {
		t.Fatal("config view does not carry the switches")
	}
}
