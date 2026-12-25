#!/usr/bin/env bash
# Reruns the macOS jobs GitHub cancelled because no hosted runner took them.
#
# Such a job ends "cancelled" after 15 minutes without having run a step. Only
# those are touched: a job that ran and failed, or that a person cancelled,
# stays as it is. Rerunning a release's macOS job also reruns the jobs that
# depend on it, which adds the macOS files to the release.
#
# Usage: GH_REPO=owner/repo rerun-unstarted-macos.sh [--dry-run]
set -euo pipefail

: "${GH_REPO:?GH_REPO is required}"
dry_run=false
[[ "${1:-}" == "--dry-run" ]] && dry_run=true

max_attempts=8
since="$(date -u -d '24 hours ago' +%Y-%m-%dT%H:%M:%SZ)"

for workflow in build.yml mobile-engine.yml; do
  # A mobile run is worth another try only while its pull request is open;
  # GitHub lists just the open ones here. A release run always is.
  filter='.workflow_runs[] | select(.conclusion == "failure" or .conclusion == "cancelled")'
  if [[ "${workflow}" == "mobile-engine.yml" ]]; then
    filter+=' | select(.event == "workflow_dispatch" or (.pull_requests | length) > 0)'
  fi
  runs="$(gh api --method GET "repos/${GH_REPO}/actions/workflows/${workflow}/runs" \
    -f created=">=${since}" -f status=completed -f per_page=50 \
    --jq "${filter} | \"\(.id) \(.run_attempt)\"")"

  while read -r run attempt; do
    [[ -n "${run}" ]] || continue
    # Anything else that did not succeed needs a person, not a rerun. The jobs
    # skipped because of the macOS one do not count.
    jobs="$(gh api "repos/${GH_REPO}/actions/runs/${run}/jobs?filter=latest&per_page=100" \
      --jq '.jobs[] | select(.conclusion != "success" and .conclusion != "skipped") | "\(.id) \(.conclusion) \(.labels | join(","))"')"
    [[ -n "${jobs}" ]] || continue

    unstarted=true
    while read -r job conclusion labels; do
      if [[ "${conclusion}" != "cancelled" || "${labels}" != macos-* ]] ||
        ! gh api "repos/${GH_REPO}/check-runs/${job}/annotations" --jq '.[].message' |
          grep -Fq "not acquired by Runner"; then
        unstarted=false
      fi
    done <<<"${jobs}"
    if [[ "${unstarted}" != true ]]; then
      echo "${workflow} run ${run}: left alone, not a runner shortage"
      continue
    fi

    if ((attempt >= max_attempts)); then
      echo "::warning::${workflow} run ${run}: no macOS runner after ${attempt} attempts; rerun it by hand."
    elif [[ "${dry_run}" == true ]]; then
      echo "${workflow} run ${run}: would rerun (attempt ${attempt})"
    else
      gh api --method POST "repos/${GH_REPO}/actions/runs/${run}/rerun-failed-jobs" >/dev/null
      echo "${workflow} run ${run}: rerun after attempt ${attempt}"
    fi
  done <<<"${runs}"
done
