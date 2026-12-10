#!/usr/bin/env bash
# Sets the "FB Tests" commit status on every open percona/pmm PR from the FB Tests run of
# the open feature build (Percona-Lab/pmm-submodules PR) whose ci.yml builds the PR's branch.
#
# Environment:
#   GH_TOKEN      required; statuses:write on PMM_REPO, read on FB_REPO
#   PMM_REPO      default percona/pmm
#   FB_REPO       default Percona-Lab/pmm-submodules
#   FB_WORKFLOW   default pmm-qa-fb-checks.yml (the "FB Tests" workflow)
#   FB_RUN_PAGES  pages of 100 FB Tests runs to read, newest first, default 3
#   DRY_RUN       when set, prints the statuses and writes none

set -euo pipefail

PMM_REPO="${PMM_REPO:-percona/pmm}"
PMM_REPO="${PMM_REPO,,}"
FB_REPO="${FB_REPO:-Percona-Lab/pmm-submodules}"
FB_WORKFLOW="${FB_WORKFLOW:-pmm-qa-fb-checks.yml}"
FB_RUN_PAGES="${FB_RUN_PAGES:-3}"
DRY_RUN="${DRY_RUN:-}"
CONTEXT="FB Tests"
SUBMODULE="pmm"

work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
git -C "${work}" init -q
git -C "${work}" remote add origin "https://github.com/${FB_REPO}.git"

# owner/repo of a GitHub URL, without .git
repo_of() {
  local url="${1%.git}"
  url="${url#https://github.com/}"
  url="${url#git@github.com:}"
  echo "${url,,}"
}

pmm_query='
query($owner: String!, $name: String!, $context: String!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: OPEN, first: 50, after: $after) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number headRefName headRefOid
        headRepository { nameWithOwner }
        files(first: 100) { totalCount nodes { path } }
        commits(last: 1) { nodes { commit {
          committedDate
          status { context(name: $context) { state description } }
        } } }
      }
    }
  }
}'

# sha<TAB>pr<TAB>head_ref<TAB>head_repo<TAB>committed<TAB>docs_only<TAB>cur_state<TAB>cur_desc,
# "-" for an empty field since read collapses adjacent tabs.
pmm_list="${work}/pmm.tsv"
: >"${pmm_list}"
after=""
while :; do
  args=(-f query="${pmm_query}" -f owner="${PMM_REPO%%/*}" -f name="${PMM_REPO#*/}" -f context="${CONTEXT}")
  [[ -z "${after}" ]] || args+=(-f after="${after}")
  page="$(gh api graphql "${args[@]}")"
  jq -r '.data.repository.pullRequests.nodes[]
    | (.commits.nodes[0].commit) as $c
    | ($c.status.context // {}) as $s
    | (.files.totalCount <= 100 and .files.totalCount > 0
       and all(.files.nodes[].path; test("^(documentation|\\.github)/"))) as $docs
    | [.headRefOid, .number, .headRefName, ((.headRepository.nameWithOwner // "-") | ascii_downcase),
       $c.committedDate, (if $docs then 1 else 0 end),
       (($s.state // "-") | ascii_downcase), ($s.description // "-")] | @tsv' <<<"${page}" >>"${pmm_list}"
  [[ "$(jq -r '.data.repository.pullRequests.pageInfo.hasNextPage' <<<"${page}")" = true ]] || break
  after="$(jq -r '.data.repository.pullRequests.pageInfo.endCursor' <<<"${page}")"
done

# number<TAB>head_ref<TAB>head_sha of the open FB PRs from FB_REPO itself: Jenkins builds no fork.
fb_list="${work}/fb.tsv"
gh api --paginate "repos/${FB_REPO}/pulls?state=open&per_page=100" \
  --jq ".[] | select((.head.repo.full_name // \"\" | ascii_downcase) == \"${FB_REPO,,}\")
        | [.number, .head.ref, .head.sha] | @tsv" >"${fb_list}"

# head_branch<TAB>head_sha<TAB>created_at<TAB>status<TAB>conclusion<TAB>url, newest first
runs="${work}/runs.tsv"
: >"${runs}"
for ((p = 1; p <= FB_RUN_PAGES; p++)); do
  gh api "repos/${FB_REPO}/actions/workflows/${FB_WORKFLOW}/runs?per_page=100&page=${p}" \
    --jq '.workflow_runs[] | [.head_branch, .head_sha, .created_at, .status, (.conclusion // "-"), .html_url] | @tsv' \
    >>"${runs}"
done

refspecs=()
while IFS=$'\t' read -r number _ _; do
  refspecs+=("+refs/pull/${number}/head:refs/fb/${number}")
done <"${fb_list}"
if (( ${#refspecs[@]} )); then
  timeout 300 git -C "${work}" fetch -q --depth=1 origin "${refspecs[@]}"
fi

# One line per FB that builds a percona/pmm branch:
#   head_repo:branch<TAB>fb<TAB>verdict<TAB>run_created<TAB>url<TAB>description
# verdict: success, pending or failure; a success still needs to postdate the PR's last commit.
fbs="${work}/fbs.tsv"
: >"${fbs}"
while IFS=$'\t' read -r number fb_ref fb_sha; do
  ref="refs/fb/${number}"
  git -C "${work}" cat-file -e "${ref}:ci.yml" 2>/dev/null || continue
  entry="$(git -C "${work}" show "${ref}:ci.yml" |
    yq -r ".deps // [] | .[] | select(.name == \"${SUBMODULE}\") | [(.branch // \"\"), (.url // \"\")] | join(\" \")" \
      2>/dev/null | head -n1)" || continue
  read -r branch url <<<"${entry}"
  [[ -n "${branch:-}" ]] || continue
  head_repo="$(repo_of "${url:-https://github.com/${PMM_REPO}}")"

  run="$(awk -F'\t' -v b="${fb_ref}" '($1 "") == (b "") { print; exit }' "${runs}")"
  fb_url="https://github.com/${FB_REPO}/pull/${number}"
  run_created="-"
  if [[ -z "${run}" ]]; then
    verdict=pending url="${fb_url}" desc="Waiting for FB Tests of ${FB_REPO}#${number}"
  else
    IFS=$'\t' read -r _ run_sha run_created run_status run_conclusion run_url <<<"${run}"
    url="${run_url}"
    if [[ "${run_sha}" != "${fb_sha}" ]]; then
      verdict=pending desc="Waiting for FB Tests of the latest commit of ${FB_REPO}#${number}"
    elif [[ "${run_status}" != completed ]]; then
      verdict=pending desc="FB Tests running on ${FB_REPO}#${number}"
    elif [[ "${run_conclusion}" = success ]]; then
      verdict=success desc="FB Tests passed on ${FB_REPO}#${number}"
    else
      verdict=failure desc="FB Tests ${run_conclusion} on ${FB_REPO}#${number}"
    fi
  fi
  printf '%s:%s\t%s\t%s\t%s\t%s\t%s\n' "${head_repo}" "${branch}" "${number}" "${verdict}" \
    "${run_created}" "${url}" "${desc}" >>"${fbs}"
done <"${fb_list}"

# Sets gate_state, gate_desc and gate_url for one PR. Across several FBs a fresh pass wins,
# then a wait, then a failure.
evaluate() {
  local key="$1" committed="$2" docs_only="$3" rank best=-1 fb verdict created url desc
  while IFS=$'\t' read -r _ fb verdict created url desc; do
    if [[ "${verdict}" = success && ! "${created}" > "${committed}" ]]; then
      verdict=pending
      desc="FB Tests predate the PR's last commit: rebuild ${FB_REPO}#${fb}"
    fi
    case "${verdict}" in
      success) rank=2 ;;
      pending) rank=1 ;;
      *) rank=0 ;;
    esac
    if (( rank > best )); then
      best=${rank} gate_state=${verdict} gate_desc=${desc} gate_url=${url}
    fi
  done < <(awk -F'\t' -v k="${key}" '($1 "") == (k "")' "${fbs}")

  if (( best >= 0 )); then
    return
  fi
  gate_url="https://github.com/${FB_REPO}"
  if [[ "${docs_only}" = 1 ]]; then
    gate_state=success gate_desc="Changes only documentation or .github: no feature build needed"
  else
    gate_state=pending gate_desc="No open feature build in ${FB_REPO} builds this branch"
  fi
}

# Only the first PR of a shared head commit sets its status.
declare -A seen
while IFS=$'\t' read -r sha number head_ref head_repo committed docs_only cur_state cur_desc; do
  [[ -z "${seen[${sha}]+x}" ]] || continue
  seen[${sha}]=1
  evaluate "${head_repo}:${head_ref}" "${committed}" "${docs_only}"
  gate_desc="${gate_desc:0:140}"
  if [[ "${cur_state}" = "${gate_state}" && "${cur_desc}" = "${gate_desc:--}" ]]; then
    continue
  fi
  echo "#${number} (${sha:0:12}): ${gate_state} -- ${gate_desc}"
  [[ -z "${DRY_RUN}" ]] || continue
  gh api -X POST "repos/${PMM_REPO}/statuses/${sha}" \
    -f state="${gate_state}" -f context="${CONTEXT}" -f description="${gate_desc}" \
    -f target_url="${gate_url}" --silent
done <"${pmm_list}"
