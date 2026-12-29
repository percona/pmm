#!/usr/bin/env bash
# Start one PMM Server on a Linode for a perf run, from stackscripts/pmm_server.sh, and wait until
# it accepts the login. Prints pmm_ip= and firewall_id= on stdout, progress on stderr.
set -Eeuo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: start_pmm_server.sh <docker_image>

Required environment:
  PERF_RUN_ID          batch id, 1-23 of [A-Za-z0-9_.-]
  PMM_SERVER_PASSWORD  admin password to set (12+ characters, upper and lower case, digit, symbol)

Optional environment:
  LINODE_TYPE          default: g6-dedicated-4
  LINODE_REGION        default: us-east
  PERF_EXPIRES_HOURS   hours before the nightly cleanup deletes the server; default: 72
  PMM_PERF_SSH_PUBKEY  SSH public key to authorize; port 22 stays closed without PERF_SSH_FROM
  PERF_SSH_FROM        IPv4 address allowed to reach port 22
EOF
  exit 2
}

[ "$#" -eq 1 ] || usage
: "${PERF_RUN_ID:?set PERF_RUN_ID}" "${PMM_SERVER_PASSWORD:?set PMM_SERVER_PASSWORD}"
# The firewall label is pmm-perf-<id> and Linode caps firewall labels at 32 characters.
[[ "$PERF_RUN_ID" =~ ^[A-Za-z0-9_.-]{1,23}$ ]] || { echo "PERF_RUN_ID must be 1-23 of [A-Za-z0-9_.-], got: $PERF_RUN_ID" >&2; exit 2; }
PERF_EXPIRES_HOURS=${PERF_EXPIRES_HOURS:-72}
[[ "$PERF_EXPIRES_HOURS" =~ ^[1-9][0-9]*$ ]] || { echo "PERF_EXPIRES_HOURS must be a positive integer, got: $PERF_EXPIRES_HOURS" >&2; exit 2; }
for c in linode-cli jq curl; do command -v "$c" >/dev/null || { echo "$c is required" >&2; exit 1; }; done

SS_LABEL=pmm-server-perf
SS_PATH="$(dirname "$0")/stackscripts/pmm_server.sh"
EXPIRES=$(($(date +%s) + PERF_EXPIRES_HOURS * 3600))

# Only a half-built server is deleted here: a ready one must outlive this script.
cleanup_on_fail() {
  trap - ERR TERM INT HUP
  echo "server start failed -- tearing down batch pmm-qa-perf-run:${PERF_RUN_ID}" >&2
  PMM_PERF_TAG="pmm-qa-perf-run:${PERF_RUN_ID}" bash "$(dirname "$0")/teardown_perf_linodes.sh" >&2 || true
}
trap cleanup_on_fail ERR
trap 'cleanup_on_fail; exit 143' TERM
trap 'cleanup_on_fail; exit 130' INT
trap 'cleanup_on_fail; exit 129' HUP

ss_id=$(linode-cli stackscripts list --label "$SS_LABEL" --is_public false --json | jq -r '.[0].id // empty')
if [ -z "$ss_id" ]; then
  ss_id=$(linode-cli stackscripts create --json --label "$SS_LABEL" --images linode/ubuntu24.04 \
    --is_public false --script "$(cat "$SS_PATH")" | jq -r '.[0].id')
else
  linode-cli stackscripts update "$ss_id" --images linode/ubuntu24.04 --script "$(cat "$SS_PATH")" >/dev/null
fi

ssh_args=()
[ -z "${PMM_PERF_SSH_PUBKEY:-}" ] || ssh_args=(--authorized_keys "$PMM_PERF_SSH_PUBKEY")
created=$(linode-cli linodes create --json \
  --type "${LINODE_TYPE:-g6-dedicated-4}" \
  --region "${LINODE_REGION:-us-east}" \
  --image linode/ubuntu24.04 \
  --label "pmm-perf-server-$PERF_RUN_ID" \
  --stackscript_id "$ss_id" \
  --stackscript_data "$(jq -nc --arg h "pmm-perf-$PERF_RUN_ID" --arg p "$PMM_SERVER_PASSWORD" --arg d "$1" \
    '{hostname:$h, password:$p, docker:$d}')" \
  --root_pass "$(openssl rand -base64 32)" \
  --tags pmm-qa-perf --tags "pmm-qa-perf-run:$PERF_RUN_ID" --tags "expires-$EXPIRES" \
  "${ssh_args[@]}")
server_id=$(jq -r '.[0].id' <<<"$created")
pmm_ip=$(jq -r '.[0].ipv4[0]' <<<"$created")
echo "server $server_id at $pmm_ip, expires $(date -u -d "@$EXPIRES" +%FT%TZ)" >&2

rules=$(jq -nc --arg ssh "${PERF_SSH_FROM:-}" '
  [{protocol:"TCP", ports:"443", addresses:{ipv4:["0.0.0.0/0"]}, action:"ACCEPT", label:"pmm-https"}]
  + (if $ssh == "" then [] else [{protocol:"TCP", ports:"22", addresses:{ipv4:[$ssh + "/32"]}, action:"ACCEPT", label:"ssh"}] end)')
firewall_id=$(linode-cli firewalls create --json --label "pmm-perf-$PERF_RUN_ID" \
  --rules.inbound_policy DROP --rules.outbound_policy ACCEPT \
  --rules.inbound "$rules" --devices.linodes "$server_id" | jq -r '.[0].id')

# readyz answers before the StackScript's password change lands, so wait for the login itself.
code=000
curl_password=${PMM_SERVER_PASSWORD//\\/\\\\}
curl_password=${curl_password//\"/\\\"}
for _ in $(seq 60); do
  code=$(printf 'user = "admin:%s"\n' "$curl_password" \
    | curl -sk -m 10 -o /dev/null -w '%{http_code}' --config - "https://${pmm_ip}/v1/server/version" || true)
  [ "$code" = 200 ] && break
  sleep 15
done
[ "$code" = 200 ] || { echo "PMM Server did not accept the login within 15 minutes (last answer: $code)" >&2; false; }
echo "PMM Server is ready" >&2

trap - ERR TERM INT HUP
printf 'pmm_ip=%s\nfirewall_id=%s\n' "$pmm_ip" "$firewall_id"
