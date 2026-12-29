#!/usr/bin/env bash
# Upgrade PMM under load on Linode, one step per call, so CI shows each one with its own log and time.
# The steps share their state in PERF_DIR. Whatever happens, finish with cleanup: nothing else deletes the VMs.
set -Eeuo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: upgrade_under_load.sh <step>

Steps, in order; repeat upgrade and measure for each version on the path:
  server                 start PMM Server on FROM_TAG
  clients                start the client VMs and connect the clients
  measure                hold the load, then measure
  upgrade <owner> <tag>  move PMM Server and the clients to that build
  report                 compare each version with the one before; exits 1 when the last one fails a check
  evidence               save PMM Server's logs and metrics, to look into a failure
  cleanup                delete this run's VMs, and any other perf VM past its expiry

Environment:
  PERF_RUN_ID      required; batch id, 1-23 of [A-Za-z0-9_.-]
  LINODE_CLI_TOKEN required; Linodes, StackScripts and Firewalls, read/write
  PERF_DIR         state, report and evidence; default: perf-run
  FROM_TAG         percona/pmm-server and pmm-client tag to start on; default: 3 (last release)
  PERF_CLIENTS     pmm-client containers, each its own node, 60 on a VM; default: 50
  PERF_SERVER_TYPE Linode type of PMM Server; default: g6-dedicated-8
  PERF_WARMUP_MIN  minutes of load before each measurement; default: 20
  PERF_WINDOW_MIN  minutes measured; default: 20
EOF
  exit 2
}

[ "$#" -eq 1 ] || { [ "$#" -eq 3 ] && [ "$1" = upgrade ]; } || usage
: "${PERF_RUN_ID:?set PERF_RUN_ID}"
# Without a token linode-cli waits for a browser login instead of failing.
: "${LINODE_CLI_TOKEN:?set LINODE_CLI_TOKEN (in CI, the LINODE_TOKEN repository secret)}"
HERE=$(cd "$(dirname "$0")" && pwd)
RUN_TAG="pmm-qa-perf-run:$PERF_RUN_ID"
FROM_TAG=${FROM_TAG:-3}
PERF_CLIENTS=${PERF_CLIENTS:-50}
CLIENTS_PER_VM=60
PERF_WARMUP_MIN=${PERF_WARMUP_MIN:-20}
PERF_WINDOW_MIN=${PERF_WINDOW_MIN:-20}
umask 077
mkdir -p "${PERF_DIR:=perf-run}"
PERF_DIR=$(cd "$PERF_DIR" && pwd)
touch "$PERF_DIR/state"
CLIENT_IPS=() MEASURED=()
# shellcheck disable=SC1091
. "$PERF_DIR/state"

save() { printf '%s=%q\n' "$1" "$2" >>"$PERF_DIR/state"; }
on() {
  local ip=$1; shift
  ssh -i "$PERF_DIR/key" -o "UserKnownHostsFile=$PERF_DIR/known_hosts" -o StrictHostKeyChecking=accept-new \
    -o LogLevel=ERROR -o ConnectTimeout=10 -o ServerAliveInterval=30 -o BatchMode=yes "root@$ip" "$@"
}
pmm() { # path [curl args...]; the password goes on stdin, never argv
  local path=$1; shift
  printf 'user = "admin:%s"\n' "$PMM_SERVER_PASSWORD" | curl -ksSf --config - "$@" "https://$PMM_IP$path"
}
server_version() { pmm /v1/server/version -m 20 | jq -r '.version // empty'; }

client_env() { # ip image
  on "$1" 'umask 077; cat >/root/perf/run.env' <<EOF
PMM_AGENT_SERVER_ADDRESS=$PMM_IP:443
PMM_AGENT_SERVER_USERNAME=admin
PMM_AGENT_SERVER_PASSWORD=$PMM_SERVER_PASSWORD
PMM_AGENT_SERVER_INSECURE_TLS=1
PMM_AGENT_SETUP_METRICS_MODE=push
DB_PASSWORD=$DB_PASSWORD
CLIENT_IMAGE=$2
EOF
}
wait_all() { # pids; fails when one of them failed
  local pid rc=0
  for pid; do wait "$pid" || rc=1; done
  return "$rc"
}

step_server() {
  rm -rf "${PERF_DIR:?}"/{state,key,key.pub,known_hosts,evidence} "$PERF_DIR"/perf-report-*.json
  PMM_SERVER_PASSWORD="Pmm-$(openssl rand -hex 12)-Z9"
  [ -z "${GITHUB_ACTIONS:-}" ] || echo "::add-mask::$PMM_SERVER_PASSWORD"
  save PMM_SERVER_PASSWORD "$PMM_SERVER_PASSWORD"
  save DB_PASSWORD "$(openssl rand -hex 12)"
  ssh-keygen -q -t ed25519 -N '' -C "pmm-perf-$PERF_RUN_ID" -f "$PERF_DIR/key"
  PMM_PERF_SSH_PUBKEY=$(cat "$PERF_DIR/key.pub")
  PERF_SSH_FROM=$(curl -fsS -4 --retry 3 https://checkip.amazonaws.com)
  export PERF_RUN_ID PMM_SERVER_PASSWORD PMM_PERF_SSH_PUBKEY PERF_SSH_FROM
  LINODE_TYPE=${PERF_SERVER_TYPE:-g6-dedicated-8} PERF_EXPIRES_HOURS=5 \
    bash "$HERE/start_pmm_server.sh" "percona/pmm-server:$FROM_TAG" >"$PERF_DIR/server"
  PMM_IP=$(sed -n 's/^pmm_ip=//p' "$PERF_DIR/server")
  save PMM_IP "$PMM_IP"
  save FIREWALL_ID "$(sed -n 's/^firewall_id=//p' "$PERF_DIR/server")"
  echo "PMM Server $(server_version) is ready"
}

start_clients() { # ip first-client count
  for _ in $(seq 60); do on "$1" true 2>/dev/null </dev/null && break; sleep 10; done
  tar -C "$HERE" -c clients | on "$1" 'mkdir -p /root/perf && tar -C /root/perf -x'
  on "$1" 'curl -fsSL https://get.docker.com | sh >/root/docker-install.log 2>&1' </dev/null
  client_env "$1" "percona/pmm-client:$FROM_TAG"
  on "$1" "bash /root/perf/clients/load.sh start $2 $3" </dev/null
}

step_clients() {
  local created first left pids=()
  for ((first = 1; first <= PERF_CLIENTS; first += CLIENTS_PER_VM)); do
    created=$(linode-cli linodes create --json \
      --type g6-dedicated-16 \
      --region "${LINODE_REGION:-us-east}" \
      --image linode/ubuntu24.04 \
      --label "pmm-perf-clients-$PERF_RUN_ID-$first" \
      --root_pass "$(openssl rand -base64 32)" \
      --authorized_keys "$(cat "$PERF_DIR/key.pub")" \
      --tags pmm-qa-perf --tags "$RUN_TAG" --tags "expires-$(($(date +%s) + 5 * 3600))")
    linode-cli firewalls device-create --type linode --id "$(jq -r '.[0].id' <<<"$created")" "$FIREWALL_ID" >/dev/null
    CLIENT_IPS+=("$(jq -r '.[0].ipv4[0]' <<<"$created")")
    echo "CLIENT_IPS+=(${CLIENT_IPS[-1]})" >>"$PERF_DIR/state"
    left=$((PERF_CLIENTS - first + 1))
    start_clients "${CLIENT_IPS[-1]}" "$first" "$((left < CLIENTS_PER_VM ? left : CLIENTS_PER_VM))" &
    pids+=($!)
  done
  wait_all "${pids[@]}"
}

step_measure() {
  echo "$PERF_WARMUP_MIN min of load, then $PERF_WINDOW_MIN min measured"
  sleep $(((PERF_WARMUP_MIN + PERF_WINDOW_MIN) * 60))
  printf 'MEASURED+=(%q)\n' "$(server_version) $(date +%s)" >>"$PERF_DIR/state"
}

upgrade_clients() { # ip image
  client_env "$1" "$2"
  on "$1" 'bash /root/perf/clients/load.sh upgrade' </dev/null
}

step_upgrade() { # image owner, tag
  local version="" ip pids=()
  on "$PMM_IP" "bash /root/run_pmm_server.sh $1/pmm-server:$2" </dev/null
  for _ in $(seq 60); do
    version=$(server_version 2>/dev/null || true)
    [ -n "$version" ] && break
    sleep 10
  done
  [ -n "$version" ] || { echo "PMM Server did not come back after the upgrade" >&2; exit 1; }
  for ip in "${CLIENT_IPS[@]}"; do upgrade_clients "$ip" "$1/pmm-client:$2" & pids+=($!); done
  wait_all "${pids[@]}"
  echo "PMM Server and the clients are on $version"
}

step_report() {
  local i last=$((${#MEASURED[@]} - 1))
  [ "$last" -ge 1 ] || { echo "a report needs two measurements" >&2; exit 1; }
  export PERF_CLIENTS PERF_WINDOW_MIN PMM_SERVER_PASSWORD FROM_VERSION BASELINE_END TO_VERSION AFTER_END
  for ((i = 1; i <= last; i++)); do
    read -r FROM_VERSION BASELINE_END <<<"${MEASURED[i - 1]}"
    read -r TO_VERSION AFTER_END <<<"${MEASURED[i]}"
    PERF_RUN_ID="$PERF_RUN_ID$([ "$i" = "$last" ] || echo "-$i")" \
      PERF_REPORT="$PERF_DIR/perf-report-$i.json" bash "$HERE/report.sh" "https://$PMM_IP"
  done
  # Only the last upgrade ends in the build under test; the ones before it are between releases.
  [ "$(jq -r .status "$PERF_DIR/perf-report-$last.json")" = pass ]
}

step_evidence() {
  [ -n "${PMM_IP:-}" ] || { echo "PMM Server never started"; return; }
  mkdir -p "$PERF_DIR/evidence"
  pmm /logs.zip -m 300 -o "$PERF_DIR/evidence/pmm-server-logs.zip" || echo "could not read PMM Server's logs" >&2
  curl -fsSL --retry 3 -o "$PERF_DIR/pmm-dump" https://github.com/percona/pmm-dump/releases/download/v0.8.4-ga/pmm-dump
  chmod +x "$PERF_DIR/pmm-dump"
  # PMM's own processes, such as pmm-managed, report without a node_name.
  PMM_URL="https://$PMM_IP" PMM_USER=admin PMM_PASS=$PMM_SERVER_PASSWORD "$PERF_DIR/pmm-dump" export \
    --allow-insecure-certs --no-encryption --no-dump-qan --ts-selector='{node_name="pmm-server" or node_name=""}' \
    --dump-path="$PERF_DIR/evidence/pmm-server-metrics.tar.gz"
}

step_cleanup() {
  PMM_PERF_TAG=$RUN_TAG bash "$HERE/teardown_perf_linodes.sh"
  bash "$HERE/teardown_perf_linodes.sh" --expired
}

case "$1" in
  server | clients | measure | report | evidence | cleanup) "step_$1" ;;
  upgrade) [ "$#" -eq 3 ] || usage; step_upgrade "$2" "$3" ;;
  *) usage ;;
esac
