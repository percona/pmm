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
#   JENKINS_CONTEXT  default continuous-integration/jenkins/pr-head (FB build status)
#   DRY_RUN       when set, prints the statuses and writes none

set -euo pipefail

PMM_REPO="${PMM_REPO:-percona/pmm}"
PMM_REPO="${PMM_REPO,,}"
FB_REPO="${FB_REPO:-Percona-Lab/pmm-submodules}"
FB_WORKFLOW="${FB_WORKFLOW:-pmm-qa-fb-checks.yml}"
FB_RUN_PAGES="${FB_RUN_PAGES:-3}"
JENKINS_CONTEXT="${JENKINS_CONTEXT:-continuous-integration/jenkins/pr-head}"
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
        files(first: 100) { totalCount nodes { path changeType } }
        timelineItems(itemTypes: [HEAD_REF_FORCE_PUSHED_EVENT], last: 1) {
          nodes { ... on HeadRefForcePushedEvent { createdAt } }
        }
        commits(last: 1) { nodes { commit {
          committedDate
          checkSuites(first: 50) { nodes { createdAt branch { name } } }
          status { context(name: $context) { state description } }
        } } }
      }
    }
  }
}'

# sha<TAB>pr<TAB>head_ref<TAB>head_repo<TAB>pushed<TAB>docs_only<TAB>cur_state<TAB>cur_desc,
# pushed: the head's first check suite on the PR branch, which GitHub creates when the branch
# gets the commit; a commit made before a build but pushed after it has an older committer
# date, and one pushed to another branch first has older suites there. A force-push back to
# an older commit keeps that commit's old suites, so the last force-push counts too. "unknown"
# when the branch has no suite yet, which keeps a pass pending.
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
    | .headRefName as $branch
    | ([.timelineItems.nodes[].createdAt] | max) as $forced
    | ($c.status.context // {}) as $s
    | (.files.totalCount <= 100 and .files.totalCount > 0
       and all(.files.nodes[]; .changeType != "RENAMED" and (.path | test("^(documentation|testing|\\.github)/")))) as $docs
    | [.headRefOid, .number, .headRefName, ((.headRepository.nameWithOwner // "-") | ascii_downcase),
       (([$c.checkSuites.nodes[] | select(.branch.name == $branch) | .createdAt] | min) as $own
        | if $own then [$c.committedDate, $own, $forced] | max else "unknown" end),
       (if $docs then 1 else 0 end),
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
#   head_repo:branch<TAB>fb<TAB>verdict<TAB>build_started<TAB>url<TAB>description
# verdict: success, pending or failure; a success still needs a build that started after the PR
# head was pushed, since Jenkins builds whatever the branch holds when the build starts.
fbs="${work}/fbs.tsv"
: >"${fbs}"
while IFS=$'\t' read -r number fb_ref fb_sha; do
  ref="refs/fb/${number}"
  # A push between the listing and the fetch would pair this ci.yml with another commit's run.
  [[ "$(git -C "${work}" rev-parse --verify -q "${ref}^{commit}")" = "${fb_sha}" ]] || continue
  git -C "${work}" cat-file -e "${ref}:ci.yml" 2>/dev/null || continue
  entry="$(git -C "${work}" show "${ref}:ci.yml" |
    yq -r ".deps // [] | .[] | select(.name == \"${SUBMODULE}\") | [(.branch // \"\"), (.url // \"\")] | join(\" \")" \
      2>/dev/null | head -n1)" || continue
  read -r branch url <<<"${entry}"
  [[ -n "${branch:-}" ]] || continue
  head_repo="$(repo_of "${url:-https://github.com/${PMM_REPO}}")"

  run="$(awk -F'\t' -v b="${fb_ref}" '($1 "") == (b "") { print; exit }' "${runs}")"
  if [[ -z "${run}" ]]; then
    run="$(gh api "repos/${FB_REPO}/actions/workflows/${FB_WORKFLOW}/runs?head_sha=${fb_sha}&per_page=1" \
      --jq '.workflow_runs[] | [.head_branch, .head_sha, .created_at, .status, (.conclusion // "-"), .html_url] | @tsv')"
  fi
  fb_url="https://github.com/${FB_REPO}/pull/${number}"
  build_started="-"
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
      # Jenkins dispatches FB Tests while its build still runs, so the run belongs to the one
      # build running when it was created; the build number is in each status's target URL.
      build_started="$(gh api --paginate "repos/${FB_REPO}/commits/${fb_sha}/statuses?per_page=100" \
        --jq ".[] | select(.context == \"${JENKINS_CONTEXT}\")
              | [((.target_url // \"\") | capture(\"/(?<n>[0-9]+)/display/redirect$\")? | .n) // \"-\",
                 .state, .created_at] | @tsv" |
        awk -F'\t' -v r="${run_created}" '
          $1 != "-" && $2 == "pending" && (!($1 in s) || $3 < s[$1]) { s[$1] = $3 }
          $1 != "-" && $2 != "pending" && (!($1 in e) || $3 < e[$1]) { e[$1] = $3 }
          END {
            for (n in s) if (s[n] <= r && (!(n in e) || e[n] >= r)) { c++; st = s[n] }
            if (c == 1) print st
          }')"
      if [[ -z "${build_started}" ]]; then
        build_started="-"
        verdict=pending desc="Cannot match FB Tests to one Jenkins build of ${FB_REPO}#${number}"
      fi
    else
      verdict=failure desc="FB Tests ${run_conclusion} on ${FB_REPO}#${number}"
    fi
  fi
  printf '%s:%s\t%s\t%s\t%s\t%s\t%s\n' "${head_repo}" "${branch}" "${number}" "${verdict}" \
    "${build_started}" "${url}" "${desc}" >>"${fbs}"
done <"${fb_list}"

# Sets gate_state, gate_desc and gate_url for one PR. Across several FBs a fresh pass wins,
# then a wait, then a failure.
evaluate() {
  local key="$1" pushed="$2" docs_only="$3" rank best=-1 fb verdict started url desc
  while IFS=$'\t' read -r _ fb verdict started url desc; do
    if [[ "${verdict}" = success && "${pushed}" = unknown ]]; then
      verdict=pending
      desc="No CI on the PR branch yet, so its push time is unknown"
    elif [[ "${verdict}" = success && ! "${started}" > "${pushed}" ]]; then
      verdict=pending
      desc="FB build started before the PR's last push: rebuild ${FB_REPO}#${fb}"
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
    gate_state=success gate_desc="Changes only documentation, testing or .github: no feature build needed"
  else
    gate_state=pending gate_desc="No open feature build in ${FB_REPO} builds this branch"
  fi
}

# A commit status belongs to the commit, not the PR: when PRs share a head, the strictest
# verdict among them wins, so one PR's exemption never passes another.
declare -A sha_rank sha_state sha_desc sha_url sha_pr sha_cur_state sha_cur_desc
shas=()
while IFS=$'\t' read -r sha number head_ref head_repo pushed docs_only cur_state cur_desc; do
  evaluate "${head_repo}:${head_ref}" "${pushed}" "${docs_only}"
  case "${gate_state}" in
    failure) rank=2 ;;
    pending) rank=1 ;;
    *) rank=0 ;;
  esac
  if [[ -z "${sha_rank[${sha}]+x}" ]]; then
    shas+=("${sha}")
    sha_cur_state[${sha}]="${cur_state}" sha_cur_desc[${sha}]="${cur_desc}"
  elif (( rank <= sha_rank[${sha}] )); then
    continue
  fi
  sha_rank[${sha}]=${rank} sha_state[${sha}]=${gate_state} sha_desc[${sha}]="${gate_desc:0:140}"
  sha_url[${sha}]="${gate_url}" sha_pr[${sha}]="${number}"
done <"${pmm_list}"

for sha in "${shas[@]}"; do
  state="${sha_state[${sha}]}" desc="${sha_desc[${sha}]}"
  if [[ "${sha_cur_state[${sha}]}" = "${state}" && "${sha_cur_desc[${sha}]}" = "${desc:--}" ]]; then
    continue
  fi
  echo "#${sha_pr[${sha}]} (${sha:0:12}): ${state} -- ${desc}"
  [[ -z "${DRY_RUN}" ]] || continue
  gh api -X POST "repos/${PMM_REPO}/statuses/${sha}" \
    -f state="${state}" -f context="${CONTEXT}" -f description="${desc}" \
    -f target_url="${sha_url[${sha}]}" --silent
done
