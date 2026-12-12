//go:build !mas && !mobile

package settings

// ValidProviders returns the provider ids settings.set accepts, in the order
// the settings pane lists them. This build may spawn a subprocess, so the
// Claude Code and Antigravity CLIs are among them.
func ValidProviders() []string {
	return []string{ProviderLinettaTrial, ProviderOpenAICodex, ProviderAnthropic, ProviderGeminiNative, ProviderOpenAI, ProviderClaudeCode, ProviderAntigravity}
}

// DefaultProvider is what a new library starts on, and what an id outside
// ValidProviders falls back to.
const DefaultProvider = ProviderOpenAICodex
