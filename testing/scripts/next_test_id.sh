#!/usr/bin/env bash
# Prints the next free test ID (PMM-T0xxxx) for a test that has no Zephyr case.
#
# Usage: next_test_id.sh [count]
# Reads the IDs in the working tree and on origin/main, so fetch first. Lint
# fails when two test titles carry the same ID, which catches a clash with a PR
# that merged after this ran.
set -euo pipefail

count="${1:-1}"
cd "$(dirname "$0")/.." || exit 1

last=$(
  {
    git grep --untracked -ohE 'PMM-T0[0-9]{4}' -- '*.ts' '*.js' || true
    git grep -ohE 'PMM-T0[0-9]{4}' origin/main -- '*.ts' '*.js' 2>/dev/null || true
  } | cut -c7- | sort -n | tail -1
)
last=$((10#${last:-0}))

for ((i = 1; i <= count; i++)); do
  printf 'PMM-T%05d\n' $((last + i))
done
