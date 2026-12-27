#!/usr/bin/env bash
# Fails when total statement coverage in a Go cover profile is below a threshold.
#   check-coverage.sh <coverage.out> <threshold-percent> [label]
set -Eeuo pipefail
profile="${1:?coverage profile}"; threshold="${2:?threshold}"; label="${3:-coverage}"
[[ "$threshold" =~ ^[0-9]+([.][0-9]+)?$ ]] || { echo "threshold must be a number, got '$threshold'" >&2; exit 64; }
total="$(go tool cover -func="$profile" | awk '/^total:/ {gsub("%","",$3); print $3}')"
[[ -n "$total" ]] || { echo "could not read total coverage from $profile" >&2; exit 65; }
echo "$label: ${total}% (threshold ${threshold}%)"
if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
  printf '| %s | %s%% | %s%% |\n' "$label" "$total" "$threshold" >>"$GITHUB_STEP_SUMMARY"
fi
awk -v t="$total" -v th="$threshold" 'BEGIN { exit !(t+0 >= th+0) }' || {
  echo "::error::$label ${total}% is below the required ${threshold}%"; exit 1; }
