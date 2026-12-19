#!/usr/bin/env bash
# Linetta's story core does not talk to a language model. The MCP-first pivot
# (#47) moved AI collaboration behind the MCP boundary; the built-in agent
# (#90) brought a model client back — into two packages only, as one more
# client of the same MCP tools.
#
# This gate keeps both facts true:
#   1. The engine links no tars code at all. tars was archived; its model
#      layer now lives in internal/llm and the built-in agent's loop was
#      always written here (internal/agent), so that cancellation, the
#      activity log and the writer's limits stay in hand.
#   2. internal/llm is imported only by internal/provider and internal/agent,
#      and never reaches the story core, the MCP tool layer or the RPC
#      handlers — they are what every agent, external or built-in, runs on.
#
# internal/webtools (fact-book URL capture, Aside search) carries no model and
# may be linked anywhere. Test files are included.
set -euo pipefail
cd "$(dirname "$0")/../engine"

# Every check below captures `go list` into a variable first and only then
# matches. Piping straight into `if ... | grep` fails open: `if` suspends
# errexit for its condition, and with pipefail a `go list` that errors (a
# renamed package, a build break) yields the same "no match" the clean case
# does, so the gate would pass green while checking nothing. A capture is a
# plain assignment, so errexit still aborts on a failed `go list`.

banned='github.com/devlikebear/tars(/|$)'
all_deps=$(go list -test -deps ./...)
if grep -E "$banned" <<<"$all_deps"; then
  echo "error: the engine must not link tars — it was archived; its model layer is internal/llm" >&2
  exit 1
fi

llm='github.com/devlikebear/linetta/engine/internal/llm'
for pkg in ./internal/storycontext ./internal/storyops ./internal/mcphost ./internal/rpc/handlers; do
  deps=$(go list -test -deps "$pkg")
  if grep -qx "$llm" <<<"$deps"; then
    echo "error: $pkg must not link $llm — it is shared by every agent" >&2
    exit 1
  fi
done

# internal/agenttest carries a scripted internal/llm.Client for engineapp's
# full-stack agent test — test-only scaffolding, and imported only from test
# files. It is allowed to import llm for the same reason internal/agent is,
# but unlike internal/agent it must never appear in a shipped binary's
# dependency graph: `go list -deps ./cmd/...` must never show it. (Verified in
# CI and by hand — see Task 7's fix round for the check that confirms it.)
allowed='internal/provider|internal/agent|internal/agenttest'
# `go list` separated from the filtering on purpose: a `go list` failure must
# still abort, while an empty filter result (nobody imports it) is the pass
# case and keeps its `|| true`.
imports=$(go list -test -f '{{.ImportPath}}: {{join .Imports " "}}' ./...)
# The llm package itself and its own internal packages are not importers.
importers=$(grep -F "$llm" <<<"$imports" | cut -d: -f1 | grep -Ev "^$llm([/_. ]|$)" | grep -Ev "/($allowed)(\s+\[.*\])?$" || true)
if [ -n "$importers" ]; then
  echo "error: only internal/provider, internal/agent and internal/agenttest may import $llm; found:" >&2
  echo "$importers" >&2
  exit 1
fi

# Clio is a sibling app that reuses only the engine's plumbing. Its app and
# FFI entry point must not link the Linetta RPC handlers (and with them the
# story domain) nor any tars package. Captured first, like the checks above.
clio_deps=$(go list -deps ./internal/clio/app ./cmd/clio-ffi)
if grep -E 'internal/rpc/handlers|engine/internal/llm($|/)' <<<"$clio_deps"; then
  echo "error: internal/clio/app and cmd/clio-ffi must not link internal/rpc/handlers or internal/llm" >&2
  exit 1
fi

echo "engine deps OK: no tars; internal/llm only in provider/agent; story core clean; clio app free of rpc/handlers and llm"
