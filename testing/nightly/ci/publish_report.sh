#!/usr/bin/env bash
# Publish or update one nightly run's report on the GitHub Pages site (gh-pages
# branch, under nightly/). Re-publishing an existing run_id merges into it and
# appends its investigations, so the investigator can add findings after the run.
set -Eeuo pipefail

RUN_JSON="${1:?usage: publish_report.sh <run.json>}"
PAGES_BRANCH="${PAGES_BRANCH:-gh-pages}"
PAGE_SRC="$(cd "$(dirname "$0")/../pages" && pwd)"
SITE_SRC="$(cd "$(dirname "$0")/../.." && pwd)/pages"
LANDING_SRC="$SITE_SRC/index.html"
TESTS_PAGE_SRC="$SITE_SRC/tests/index.html"
MIGRATION_PAGE_SRC="$SITE_SRC/migration/index.html"
command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }
[ -s "$RUN_JSON" ] || { echo "missing or empty: $RUN_JSON" >&2; exit 1; }
jq -e '.run_id' "$RUN_JSON" >/dev/null || { echo "run.json needs run_id" >&2; exit 1; }
run_id="$(jq -r '.run_id' "$RUN_JSON")"
[[ "$run_id" =~ ^[A-Za-z0-9._-]+$ ]] || { echo "bad run_id: $run_id" >&2; exit 1; }

remote="${PAGES_REMOTE:-}"
if [ -z "$remote" ] && [ -n "${GITHUB_TOKEN:-}" ] && [ -n "${GITHUB_REPOSITORY:-}" ]; then
  remote="https://x-access-token:${GITHUB_TOKEN}@github.com/${GITHUB_REPOSITORY}.git"
fi
if [ -z "$remote" ]; then
  [ -z "${GITHUB_ACTIONS:-}" ] || { echo "in CI set PAGES_REMOTE, or GITHUB_TOKEN and GITHUB_REPOSITORY" >&2; exit 1; }
  remote="$(git config --get remote.origin.url)"
fi

wt="$(mktemp -d)"
trap 'rm -rf "$wt" "$wt.run.json"' EXIT
trap 'exit 143' TERM; trap 'exit 130' INT; trap 'exit 129' HUP
git clone --quiet --depth 1 --branch "$PAGES_BRANCH" "$remote" "$wt"

# The Tests page's data: every test seen in the last HISTORY_RUNS runs that kept per-test
# results, with one row per result. Older per-test files are dropped; the reports stay.
build_test_history() {
  local dir="$1" keep="${HISTORY_RUNS:-30}" f
  local -a files=()
  mapfile -t files < <(for f in "$dir"/tests/*.json; do [ -f "$f" ] && jq -r --arg f "$f" '"\(.date)\t\($f)"' "$f"; done | sort | cut -f2)
  if [ "${#files[@]}" -gt "$keep" ]; then
    rm -f "${files[@]:0:${#files[@]}-keep}" || return 1
    files=("${files[@]: -keep}")
  fi
  if [ "${#files[@]}" -eq 0 ]; then echo '{"runs":[],"urls":[],"tests":[]}' > "$dir/data/tests.json"; return 0; fi
  jq -s -c '
    sort_by(.date) as $r
    | ([$r[].tests[].url] | unique) as $urls
    | ($urls | to_entries | map({(.value): .key}) | add // {}) as $ui
    | {
        runs: ($r | map({run_id, date, image_tag, run_url})),
        urls: $urls,
        tests: ([$r | to_entries[] | .key as $i | .value.tests[] | . + {i: $i}]
          | group_by(.id)
          | map(max_by(.i) as $last | {
              id: $last.id, name: $last.name, title: $last.title, file: $last.file, suite: $last.suite,
              tags: ($last.tags // []), annotations: ($last.annotations // {}),
              h: (sort_by(.i) | map([.i, .status, ((.duration_ms // 0) / 1000 | floor), $ui[.url], .lane]
                + (if .status == "failed" then [.error // ""] else [] end)))
            }))
      }' "${files[@]}" > "$dir/data/tests.json"
}

# Called from `if`, so set -e is off inside: every step returns its own failure.
publish() {
  local dir="$wt/nightly" out run_json="$wt.run.json"
  mkdir -p "$dir/reports" "$dir/data" "$dir/tests"
  out="$dir/reports/${run_id}.json"
  # Per-test results live beside the report, so the run list stays small.
  if jq -e '(.tests // []) | length > 0' "$RUN_JSON" >/dev/null; then
    jq '{run_id, date, image_tag, run_url, tests}' "$RUN_JSON" > "$dir/tests/${run_id}.json" || return 1
  fi
  jq 'del(.tests)' "$RUN_JSON" > "$run_json" || return 1
  if [ -f "$out" ]; then
    # Investigations append. A claim ("<by> is investigating <suites>") is replaced by the
    # same author's newer claim, and dropped once that author publishes a finding for it.
    jq -s '
      .[0] as $old | .[1] as $new |
      (($old.investigations // []) + ($new.investigations // []) | unique) as $inv |
      (($old.claims // []) + ($new.claims // [])
        | group_by([.by, (.suites | sort)]) | map(max_by(.at))
        | map(. as $c | select(any($inv[]; .by == $c.by and ((.suites // []) - ($c.suites // []) | length) < (.suites // [] | length)) | not))
      ) as $claims |
      ($old * $new) + {investigations: $inv, claims: $claims}' \
      "$out" "$run_json" > "$out.new" || return 1
    mv "$out.new" "$out" || return 1
  else
    cp "$run_json" "$out" || return 1
  fi
  jq -s 'sort_by(.date)' "$dir"/reports/*.json > "$dir/data/index.json" || return 1
  build_test_history "$dir" || return 1
  cp -R "$PAGE_SRC"/. "$dir/" || return 1
  cp "$LANDING_SRC" "$wt/index.html" || return 1
  cp "$SITE_SRC"/site.css "$wt/site.css" || return 1
  mkdir -p "$wt/tests" "$wt/migration" || return 1
  cp "$TESTS_PAGE_SRC" "$wt/tests/index.html" || return 1
  cp "$MIGRATION_PAGE_SRC" "$wt/migration/index.html" || return 1
  git -C "$wt" add index.html site.css tests migration || return 1
  git -C "$wt" add -A nightly || return 1
  if git -C "$wt" diff --cached --quiet; then echo "nothing new to publish for $run_id"; return 0; fi
  git -C "$wt" \
    -c user.name="${GIT_AUTHOR_NAME:-pmm-nightly-bot}" \
    -c user.email="${GIT_AUTHOR_EMAIL:-pmm-nightly-bot@users.noreply.github.com}" \
    commit --quiet -m "nightly: publish report ${run_id}" || return 1
  git -C "$wt" push --quiet origin "$PAGES_BRANCH" || return 1
  echo "published nightly/reports/${run_id}.json to ${PAGES_BRANCH}"
}

for attempt in 1 2 3 4 5; do
  if publish; then exit 0; fi
  echo "publish attempt $attempt failed; re-syncing ${PAGES_BRANCH} and retrying" >&2
  git -C "$wt" fetch --quiet --depth 1 origin "$PAGES_BRANCH"
  git -C "$wt" reset --quiet --hard "origin/${PAGES_BRANCH}"
done
echo "failed to publish ${run_id} after 5 attempts" >&2
exit 1
