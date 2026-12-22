#!/usr/bin/env bash
# Publish one PMM release's status report to the GitHub Pages site (gh-pages, releases/).
#   publish_status.sh <report.json>
# Run by the release-orchestrator agent (pmm-ai) on every run. See ../README.md for the schema.
set -Eeuo pipefail

REPORT="${1:?usage: publish_status.sh <report.json>}"
PAGES_BRANCH="${PAGES_BRANCH:-gh-pages}"
PAGE_SRC="$(cd "$(dirname "$0")/../pages" && pwd)/index.html"
LANDING_SRC="$(cd "$(dirname "$0")/../.." && pwd)/pages/index.html"
command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }
[ -s "$REPORT" ] || { echo "missing or empty: $REPORT" >&2; exit 1; }
jq -e '(.version | test("^[0-9]+\\.[0-9]+\\.[0-9]+$")) and (.updated | type == "string") and (.steps | type == "array")
  and all(.steps[]; (.n | type == "string") and (.name | type == "string") and (.phase | type == "string" and length > 0)
    and (.state | IN("done", "failed", "running", "waiting", "pending", "skipped"))
    and ((.state | IN("failed", "waiting") | not) or (.note | type == "string" and length > 0)))' "$REPORT" >/dev/null \
  || { echo "report needs version X.Y.Z, updated, and steps with n, phase, name, a known state, and a note when failed or waiting" >&2; exit 1; }
# The site is public: security issues and personal contact data stay in the release thread (Data Classification Policy).
leak="$(jq -r '[.. | (strings, (objects | keys[])) | select(test("CVE-[0-9]{4}-[0-9]+|GHSA-[0-9a-z]{4}-|[^@/[:space:]]+@[^@/[:space:]]+\\.[a-z]{2,}|<[@!]"; "i"))] | first // empty' "$REPORT")"
[ -z "$leak" ] || { echo "report must not carry CVE or GHSA ids, email addresses or Slack mentions: $leak" >&2; exit 1; }
version="$(jq -r .version "$REPORT")"
summary="$(jq -r '[.steps[].state] | group_by(.) | map("\(length) \(.[0])") | join(", ")' "$REPORT")"

remote="${PAGES_REMOTE:-}"
if [ -z "$remote" ] && [ -n "${GITHUB_TOKEN:-}" ] && [ -n "${GITHUB_REPOSITORY:-}" ]; then
  remote="https://x-access-token:${GITHUB_TOKEN}@github.com/${GITHUB_REPOSITORY}.git"
fi
[ -n "$remote" ] || remote="$(git -C "$(dirname "$0")" config --get remote.origin.url)"

wt="$(mktemp -d)"
trap 'rm -rf "$wt"' EXIT
trap 'exit 143' TERM; trap 'exit 130' INT; trap 'exit 129' HUP
git clone --quiet --depth 1 --branch "$PAGES_BRANCH" "$remote" "$wt"

# Called from `if`, so set -e is off inside: every step returns its own failure.
publish() {
  local dir="$wt/releases"
  mkdir -p "$dir/reports" "$dir/data" || return 1
  cp "$PAGE_SRC" "$dir/index.html" || return 1
  cp "$LANDING_SRC" "$wt/index.html" || return 1
  cp "$(dirname "$LANDING_SRC")/site.css" "$wt/site.css" || return 1
  cp "$REPORT" "$dir/reports/${version}.json" || return 1
  jq -s 'sort_by(.version | split(".") | map(tonumber))' "$dir"/reports/*.json > "$dir/data/index.json" || return 1
  git -C "$wt" add index.html site.css releases/index.html "releases/reports/${version}.json" releases/data/index.json || return 1
  if git -C "$wt" diff --cached --quiet; then echo "nothing new to publish for ${version}"; return 0; fi
  git -C "$wt" \
    -c user.name="${GIT_AUTHOR_NAME:-pmm-release-bot}" \
    -c user.email="${GIT_AUTHOR_EMAIL:-pmm-release-bot@users.noreply.github.com}" \
    commit --quiet -m "release ${version}: ${summary}" || return 1
  git -C "$wt" push --quiet origin "$PAGES_BRANCH" || return 1
  echo "published releases/reports/${version}.json (${summary}) to ${PAGES_BRANCH}"
}

# A nightly or perf publish can win the race for the branch: re-sync and rebuild the index.
for attempt in 1 2 3 4 5; do
  if publish; then exit 0; fi
  echo "publish attempt $attempt failed; re-syncing ${PAGES_BRANCH} and retrying" >&2
  git -C "$wt" fetch --quiet --depth 1 origin "$PAGES_BRANCH"
  git -C "$wt" reset --quiet --hard "origin/${PAGES_BRANCH}"
  sleep $((attempt * 3))
done
echo "failed to publish ${version} after 5 attempts" >&2
exit 1
