#!/usr/bin/env bash
# Delete the load-test client VMs from linode_stackScript_load_pmm3.sh. Scoped to
# this harness's own pmm-qa-perf tag, never the account-wide pmm-qa-ephemeral (the
# Terraform QA runner and LKE clusters carry that too, and linode-cli lists
# account-wide). See README.md for usage.
set -Eeuo pipefail

DRY=0 before=null
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1 ;;
    --expired) before=$(date +%s) ;; # only VMs past their expires-<epoch> tag
    *) echo "usage: $0 [--dry-run] [--expired]" >&2; exit 2 ;;
  esac
  shift
done

TAG="${PMM_PERF_TAG:-pmm-qa-perf}"
# Refuse any tag outside this harness's own scope, so PMM_PERF_TAG can never point
# teardown at a shared tag like pmm-qa-ephemeral.
case "$TAG" in
  pmm-qa-perf|pmm-qa-perf-run:?*) ;;
  *) echo "refusing PMM_PERF_TAG='$TAG': only pmm-qa-perf or pmm-qa-perf-run:<id>" >&2; exit 2 ;;
esac
command -v linode-cli >/dev/null || { echo "linode-cli is required" >&2; exit 1; }
command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }

# linode-cli lists account-wide and defaults to one 100-row page; walk pages at the
# 500 max until a short one, so a busy account can't hide instances from teardown.
list_all() {
  local page=1 got
  while :; do
    got="$(linode-cli linodes list --json --page "$page" --page-size 500)" || return
    printf '%s' "$got" | jq -c '.[]'
    [ "$(printf '%s' "$got" | jq 'length')" -lt 500 ] && break
    page=$((page + 1))
  done
}

# index() matches the tag as an exact array element, so pmm-qa-perf can't also
# catch pmm-qa-perf-run:<id>.
rows="$(list_all | jq -r --arg tag "$TAG" --argjson before "$before" '
  select(.tags | index($tag))
  | select($before == null or any(.tags[] | select(startswith("expires-")) | ltrimstr("expires-") | tonumber; . < $before))
  | [.id, .label] | @tsv')"

n=0 fail=0
while IFS=$'\t' read -r id label; do
  [ -n "$id" ] || continue
  if [ "$DRY" -eq 1 ]; then echo "would delete linode $id ($label)"; n=$((n + 1)); continue; fi
  if linode-cli linodes delete "$id" </dev/null; then   # </dev/null: don't let it consume the row here-string
    echo "deleted linode $id ($label)"; n=$((n + 1))
  else
    echo "FAILED linode $id ($label)" >&2; fail=$((fail + 1))
  fi
done <<< "$rows"

# The server's pmm-perf-<run> firewall outlives its instance; only ones with nothing attached go.
fw=0
if [ "$DRY" -eq 0 ]; then
  firewalls="$(linode-cli firewalls list --json --page-size 500 \
    | jq -r '.[] | select((.label | startswith("pmm-perf-")) and ((.entities // []) | length) == 0) | [.id, .label] | @tsv')"
  while IFS=$'\t' read -r id label; do
    [ -n "$id" ] || continue
    if linode-cli firewalls delete "$id" </dev/null; then
      echo "deleted firewall $id ($label)"; fw=$((fw + 1))
    else
      echo "FAILED firewall $id ($label)" >&2; fail=$((fail + 1))
    fi
  done <<<"$firewalls"
fi

echo "teardown_perf_linodes: instances=$n firewalls=$fw failed=$fail$([ "$DRY" -eq 1 ] && echo ' (dry-run)') [tag=$TAG]"
[ "$fail" -eq 0 ]
