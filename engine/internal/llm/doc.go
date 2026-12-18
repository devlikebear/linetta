// Package llm is the engine's model-provider layer: provider-normalized chat,
// tool calling, model listing and image generation over the HTTP APIs and the
// local CLIs (Claude Code, Codex, Antigravity) the built-in agent can drive.
//
// It was taken from github.com/devlikebear/tars v0.77.1 (pkg/llm, MIT) when
// tars was archived, and is now maintained here. Only internal/provider,
// internal/agent and internal/agenttest may import it — see
// scripts/validate-story-core-deps.sh.
package llm
