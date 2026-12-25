#!/usr/bin/env bash
# Dispatches the repo's linters over a list of files, one linter per file kind.
# Shared by the pmm-ai commit gate (percona/pmm-ai plugins/pmm-qa/hooks) and .github/workflows/qa-lint.yml so both
# enforce exactly the same commands.
#
# Usage: lint-changed.sh <file> [<file>...]
# Paths may be absolute, or relative to the repo root or to testing/. Exits non-zero on the
# first failing linter group; every group still runs so one commit reports all
# of its problems.
set -uo pipefail

# $0 -- not CLAUDE_PROJECT_DIR: in a multi-repo cloud session that variable
# points at the parent of the clones, not at this one.
QA_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
# shellcheck source=scripts/lint/install-linters.sh
. "$QA_ROOT/scripts/lint/install-linters.sh"

cd "$QA_ROOT" || exit 1

rc=0
fail() {
  echo "  FAIL: $1" >&2
  rc=1
}

# Normalise to paths relative to testing/ and drop anything already deleted.
files=()
for arg in "$@"; do
  case "$arg" in
    "$QA_ROOT"/*) arg="${arg#"$QA_ROOT"/}" ;;
    "${QA_ROOT%/*}"/*) arg="../${arg#"${QA_ROOT%/*}"/}" ;;
  esac
  arg="${arg#./}"
  case "$arg" in
    testing/*) arg="${arg#testing/}" ;;
    .github/*) arg="../$arg" ;;
  esac
  [ -f "$arg" ] && files+=("$arg")
done
[ ${#files[@]} -eq 0 ] && exit 0

select_files() {
  local pattern="$1" f
  for f in "${files[@]}"; do
    printf '%s\n' "$f" | grep -qE "$pattern" && printf '%s\n' "$f"
  done
}

mapfile -t ts_files < <(select_files '\.ts$')
mapfile -t yaml_files < <(select_files '\.ya?ml$')
mapfile -t workflow_files < <(select_files '^\.\./\.github/workflows/.*\.ya?ml$')
mapfile -t sh_files < <(select_files '\.sh$')
mapfile -t py_files < <(select_files '\.py$')
mapfile -t tf_files < <(select_files '\.tf$')
mapfile -t docker_files < <(select_files '(^|/)Dockerfile[^/]*$')
mapfile -t compose_files < <(select_files '(^|/)(docker-)?compose[^/]*\.ya?ml$')
mapfile -t groovy_files < <(select_files '\.groovy$')
mapfile -t test_files < <(select_files '\.(js|ts)$')

# TypeScript: each Playwright workspace owns its eslint + tsconfig, so lint the
# whole workspace rather than the individual files.
if [ ${#ts_files[@]} -gt 0 ]; then
  workspaces=$(printf '%s\n' "${ts_files[@]}" | cut -d/ -f1 | sort -u)
  for ws in $workspaces; do
    [ -f "$ws/package.json" ] || continue
    grep -q '"lint"' "$ws/package.json" || continue
    echo "==> npm run lint ($ws)"
    ensure_node_modules "$QA_ROOT/$ws" || fail "npm install in $ws"
    (cd "$ws" && npm run --silent lint) || fail "eslint/tsc in $ws"
  done
fi

if [ ${#yaml_files[@]} -gt 0 ]; then
  echo "==> yamllint"
  ensure_yamllint || fail "yamllint not installed"
  yamllint --strict "${yaml_files[@]}" || fail "yamllint"
fi

if [ ${#workflow_files[@]} -gt 0 ]; then
  echo "==> actionlint"
  ensure_actionlint || fail "actionlint not installed"
  actionlint "${workflow_files[@]}" || fail "actionlint"
fi

if [ ${#sh_files[@]} -gt 0 ]; then
  echo "==> shellcheck"
  ensure_shellcheck || fail "shellcheck not installed"
  shellcheck -S warning "${sh_files[@]}" || fail "shellcheck"
fi

# The version is echoed because ruff's default rule set has widened between
# releases; ruff.toml pins the selection, and this makes a drift visible.
if [ ${#py_files[@]} -gt 0 ]; then
  ensure_ruff || fail "ruff not installed"
  echo "==> ruff ($(ruff --version 2>/dev/null))"
  ruff check "${py_files[@]}" || fail "ruff"
fi

if [ ${#tf_files[@]} -gt 0 ]; then
  echo "==> terraform fmt"
  if command -v terraform >/dev/null 2>&1; then
    for dir in $(printf '%s\n' "${tf_files[@]}" | xargs -n1 dirname | sort -u); do
      terraform fmt -check -recursive "$dir" || fail "terraform fmt: $dir"
    done
  else
    fail "terraform not installed"
  fi
fi

if [ ${#docker_files[@]} -gt 0 ]; then
  echo "==> hadolint"
  ensure_hadolint || fail "hadolint not installed"
  hadolint --failure-threshold error "${docker_files[@]}" || fail "hadolint"
fi

if [ ${#compose_files[@]} -gt 0 ]; then
  echo "==> docker compose config"
  # An overlay only validates merged onto the file it extends, in the same directory.
  declare -A compose_bases=([e2e/docker-compose-extensions.yml]=docker-compose.yml)
  if docker compose version >/dev/null 2>&1; then
    for f in "${compose_files[@]}"; do
      base=()
      [ -n "${compose_bases[$f]:-}" ] && base=(-f "${compose_bases[$f]}")
      (cd "$(dirname "$f")" && docker compose "${base[@]}" -f "$(basename "$f")" config -q) || fail "docker compose config: $f"
    done
  else
    echo "  skipped: docker compose unavailable" >&2
  fi
fi

if [ ${#groovy_files[@]} -gt 0 ]; then
  echo "==> npm-groovy-lint"
  ensure_npm_groovy_lint || fail "npm-groovy-lint not installed"
  npm-groovy-lint --failon error --files "$(printf '%s,' "${groovy_files[@]}" | sed 's/,$//')" || fail "npm-groovy-lint"
fi

# A skip parked with `skip-until: YYYY-MM-DD` becomes a lint failure on that
# date, so a temporary skip cannot quietly become permanent. CI passes every
# tracked file, so once a date is reached every PR fails here until the skip is
# revisited or the date is deliberately moved. Only skips that opted in by
# carrying the marker are checked.
if [ ${#test_files[@]} -gt 0 ]; then
  echo "==> skip-until expiry"
  mapfile -t expired < <(
    grep -HnoE 'skip-until:[[:space:]]*[0-9]{4}-[0-9]{2}-[0-9]{2}' "${test_files[@]}" 2>/dev/null |
      awk -v today="$(date -u +%F)" '
        match($0, /[0-9]{4}-[0-9]{2}-[0-9]{2}/) {
          d = substr($0, RSTART, RLENGTH)
          if (d "" <= today "") print $0
        }'
  )
  for hit in "${expired[@]}"; do
    [ -n "$hit" ] && fail "skip-until date reached -- revisit the skip or move the date: $hit"
  done
fi

# IDs from scripts/next_test_id.sh have no Zephyr case behind them, so
# nothing else stops two PRs from taking the same one. The whole tree is read,
# because the clash is with a title in a file the PR did not touch. A quoted
# bare ID counts too: a data-driven test keeps it in a table and builds the title.
if [ ${#test_files[@]} -gt 0 ]; then
  echo "==> duplicate test IDs"
  mapfile -t dup_ids < <(
    git grep --untracked -ohE "[\"'\`]PMM-T[0-9]+( \+ PMM-T[0-9]+)*( - |[\"'\`])" -- '*.test.ts' '*.spec.ts' |
      grep -oE 'PMM-T0[0-9]{4}' | sort | uniq -d
  )
  for id in "${dup_ids[@]}"; do
    [ -n "$id" ] && fail "$id is used by more than one test -- take a new one with scripts/next_test_id.sh"
  done
fi

exit $rc
