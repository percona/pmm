#!/usr/bin/env bash
# One performance run on Linode: PMM Server and N clients on the last release, a baseline, the
# upgrade of both to the build under test, and a report that compares the two (report.sh).
# A passing run deletes everything. A failing one keeps PMM Server for PERF_EXPIRES_HOURS, and
# deletes the client VM. Any other error or a cancel deletes everything.
set -Eeuo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: daily_run.sh

Required environment:
  PERF_RUN_ID          batch id, 1-23 of [A-Za-z0-9_.-]
  PMM_SERVER_PASSWORD  admin password to set (12+ characters, upper and lower case, digit, symbol)

Optional environment:
  FROM_TAG             percona/pmm-server and pmm-client tag to start on; default: 3 (last release)
  TO_TAG               perconalab/pmm-server and pmm-client tag to upgrade to; default: 3-dev-latest
  PERF_CLIENTS         pmm-client containers, each its own node; default: 50
  PERF_WARMUP_MIN      minutes of load before each measurement; default: 30
  PERF_WINDOW_MIN      minutes measured; default: 10
  PERF_EXPIRES_HOURS   hours a failed run's PMM Server stays up; default: 12
  PERF_REPORT          report path; default: perf-report.json
EOF
  exit 2
}

[ "$#" -eq 0 ] || usage
: "${PERF_RUN_ID:?set PERF_RUN_ID}" "${PMM_SERVER_PASSWORD:?set PMM_SERVER_PASSWORD}"
FROM_TAG=${FROM_TAG:-3}
TO_TAG=${TO_TAG:-3-dev-latest}
PERF_CLIENTS=${PERF_CLIENTS:-50}
PERF_WARMUP_MIN=${PERF_WARMUP_MIN:-30}
PERF_WINDOW_MIN=${PERF_WINDOW_MIN:-10}
PERF_REPORT=${PERF_REPORT:-perf-report.json}
export PERF_RUN_ID PMM_SERVER_PASSWORD PERF_CLIENTS PERF_WINDOW_MIN PERF_REPORT
export PERF_EXPIRES_HOURS=${PERF_EXPIRES_HOURS:-12}
for n in "$PERF_CLIENTS" "$PERF_WARMUP_MIN" "$PERF_WINDOW_MIN"; do
  [[ "$n" =~ ^[1-9][0-9]*$ ]] || { echo "PERF_CLIENTS, PERF_WARMUP_MIN and PERF_WINDOW_MIN must be positive integers" >&2; exit 2; }
done
for c in linode-cli jq curl ssh scp ssh-keygen; do command -v "$c" >/dev/null || { echo "$c is required" >&2; exit 1; }; done

HERE=$(cd "$(dirname "$0")" && pwd)
RUN_TAG="pmm-qa-perf-run:$PERF_RUN_ID"
tmp=$(mktemp -d)
client_id="" keep_server=0
log() { echo "[$(date -u +%FT%TZ)] $*"; }

finish() {
  local rc=$?
  trap - EXIT TERM INT HUP
  set +e
  if [ "$keep_server" = 1 ]; then
    linode-cli linodes delete "$client_id" || rc=1
    log "PMM Server https://$pmm_ip is kept for up to $PERF_EXPIRES_HOURS hours after its start"
  else
    PMM_PERF_TAG=$RUN_TAG bash "$HERE/teardown_perf_linodes.sh" || rc=1
  fi
  rm -rf "$tmp"
  exit "$rc"
}
trap finish EXIT
trap 'exit 143' TERM
trap 'exit 130' INT
trap 'exit 129' HUP

ssh-keygen -q -t ed25519 -N '' -C "pmm-perf-$PERF_RUN_ID" -f "$tmp/key"
SSH=(-i "$tmp/key" -o "UserKnownHostsFile=$tmp/known_hosts" -o StrictHostKeyChecking=accept-new -o LogLevel=ERROR
  -o ConnectTimeout=10 -o ServerAliveInterval=30 -o BatchMode=yes)
on() { local ip=$1; shift; ssh "${SSH[@]}" "root@$ip" "$@"; }

log "starting PMM Server percona/pmm-server:$FROM_TAG"
PMM_PERF_SSH_PUBKEY=$(cat "$tmp/key.pub") PERF_SSH_FROM=$(curl -fsS -4 --retry 3 https://checkip.amazonaws.com)
export PMM_PERF_SSH_PUBKEY PERF_SSH_FROM
LINODE_TYPE=g6-dedicated-8 bash "$HERE/start_pmm_server.sh" "percona/pmm-server:$FROM_TAG" >"$tmp/server"
pmm_ip=$(sed -n 's/^pmm_ip=//p' "$tmp/server")
firewall_id=$(sed -n 's/^firewall_id=//p' "$tmp/server")

log "starting the client VM"
created=$(linode-cli linodes create --json \
  --type g6-dedicated-16 \
  --region "${LINODE_REGION:-us-east}" \
  --image linode/ubuntu24.04 \
  --label "pmm-perf-clients-$PERF_RUN_ID" \
  --root_pass "$(openssl rand -base64 32)" \
  --authorized_keys "$PMM_PERF_SSH_PUBKEY" \
  --tags pmm-qa-perf --tags "$RUN_TAG" --tags "expires-$(($(date +%s) + PERF_EXPIRES_HOURS * 3600))")
client_id=$(jq -r '.[0].id' <<<"$created")
client_ip=$(jq -r '.[0].ipv4[0]' <<<"$created")
linode-cli firewalls device-create --type linode --id "$client_id" "$firewall_id" >/dev/null

for _ in $(seq 60); do on "$client_ip" true 2>/dev/null </dev/null && break; sleep 10; done
on "$client_ip" 'mkdir -p /root/perf; curl -fsSL https://get.docker.com | sh >/root/docker-install.log 2>&1' </dev/null
scp -q -r "${SSH[@]}" "$HERE/clients" "root@$client_ip:/root/perf/"

db_password=$(openssl rand -hex 12)
client_env() { # image
  on "$client_ip" 'umask 077; cat >/root/perf/run.env' <<EOF
PMM_AGENT_SERVER_ADDRESS=$pmm_ip:443
PMM_AGENT_SERVER_USERNAME=admin
PMM_AGENT_SERVER_PASSWORD=$PMM_SERVER_PASSWORD
PMM_AGENT_SERVER_INSECURE_TLS=1
PMM_AGENT_SETUP_METRICS_MODE=push
DB_PASSWORD=$db_password
CLIENT_IMAGE=$1
EOF
}
client_env "percona/pmm-client:$FROM_TAG"
on "$client_ip" "bash /root/perf/clients/load.sh start $PERF_CLIENTS" </dev/null

measure() { log "$1: $PERF_WARMUP_MIN min of load, then $PERF_WINDOW_MIN min measured"; sleep $(((PERF_WARMUP_MIN + PERF_WINDOW_MIN) * 60)); date +%s; }
server_version() {
  printf 'user = "admin:%s"\n' "$PMM_SERVER_PASSWORD" \
    | curl -ksSf -m 20 --config - "https://$pmm_ip/v1/server/version" | jq -r '.version // empty'
}

FROM_VERSION=$(server_version)
BASELINE_END=$(measure baseline | tee /dev/stderr | tail -1)

log "upgrading PMM Server and the clients to $TO_TAG"
on "$pmm_ip" "bash /root/run_pmm_server.sh perconalab/pmm-server:$TO_TAG" </dev/null
TO_VERSION=""
for _ in $(seq 60); do TO_VERSION=$(server_version 2>/dev/null || true); [ -n "$TO_VERSION" ] && break; sleep 10; done
[ -n "$TO_VERSION" ] || { echo "PMM Server did not come back after the upgrade" >&2; exit 1; }
client_env "perconalab/pmm-client:$TO_TAG"
on "$client_ip" 'bash /root/perf/clients/load.sh upgrade' </dev/null
AFTER_END=$(measure after | tee /dev/stderr | tail -1)

export FROM_VERSION TO_VERSION BASELINE_END AFTER_END
bash "$HERE/report.sh" "https://$pmm_ip"
if [ "$(jq -r .status "$PERF_REPORT")" != pass ]; then keep_server=1; exit 1; fi
