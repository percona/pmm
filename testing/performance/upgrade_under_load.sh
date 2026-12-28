#!/usr/bin/env bash
# Upgrade PMM under load on Linode, one step per call, so CI shows each one with its own log and time.
# The steps share their state in PERF_DIR. Whatever happens, finish with cleanup: nothing else deletes the VMs.
set -Eeuo pipefail

usage() {
  cat >&2 <<'EOF'
Usage: upgrade_under_load.sh <step>

Steps, in order:
  server    start PMM Server on the last release
  clients   start the client VM and connect the clients
  baseline  hold the load, then measure
  upgrade   move PMM Server and the clients to the build under test
  after     hold the load, then measure again
  report    compare both measurements; exits 1 when a check fails
  evidence  save PMM Server's logs and metrics, to look into a failure
  cleanup   delete this run's VMs, and any other perf VM past its expiry

Environment:
  PERF_RUN_ID      required; batch id, 1-23 of [A-Za-z0-9_.-]
  LINODE_CLI_TOKEN required; Linodes, StackScripts and Firewalls, read/write
  PERF_DIR         state, report and evidence; default: perf-run
  FROM_TAG         percona/pmm-server and pmm-client tag to start on; default: 3 (last release)
  TO_TAG           perconalab/pmm-server and pmm-client tag to upgrade to; default: 3-dev-latest
  PERF_CLIENTS     pmm-client containers, each its own node; default: 50
  PERF_WARMUP_MIN  minutes of load before each measurement; default: 20
  PERF_WINDOW_MIN  minutes measured; default: 20
EOF
  exit 2
}

[ "$#" -eq 1 ] || usage
: "${PERF_RUN_ID:?set PERF_RUN_ID}"
# Without a token linode-cli waits for a browser login instead of failing.
: "${LINODE_CLI_TOKEN:?set LINODE_CLI_TOKEN (in CI, the LINODE_TOKEN repository secret)}"
HERE=$(cd "$(dirname "$0")" && pwd)
RUN_TAG="pmm-qa-perf-run:$PERF_RUN_ID"
FROM_TAG=${FROM_TAG:-3}
TO_TAG=${TO_TAG:-3-dev-latest}
PERF_CLIENTS=${PERF_CLIENTS:-50}
PERF_WARMUP_MIN=${PERF_WARMUP_MIN:-20}
PERF_WINDOW_MIN=${PERF_WINDOW_MIN:-20}
umask 077
mkdir -p "${PERF_DIR:=perf-run}"
PERF_DIR=$(cd "$PERF_DIR" && pwd)
touch "$PERF_DIR/state"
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

client_env() { # image
  on "$CLIENT_IP" 'umask 077; cat >/root/perf/run.env' <<EOF
PMM_AGENT_SERVER_ADDRESS=$PMM_IP:443
PMM_AGENT_SERVER_USERNAME=admin
PMM_AGENT_SERVER_PASSWORD=$PMM_SERVER_PASSWORD
PMM_AGENT_SERVER_INSECURE_TLS=1
PMM_AGENT_SETUP_METRICS_MODE=push
DB_PASSWORD=$DB_PASSWORD
CLIENT_IMAGE=$1
EOF
}

step_server() {
  PMM_SERVER_PASSWORD="Pmm-$(openssl rand -hex 12)-Z9"
  [ -z "${GITHUB_ACTIONS:-}" ] || echo "::add-mask::$PMM_SERVER_PASSWORD"
  save PMM_SERVER_PASSWORD "$PMM_SERVER_PASSWORD"
  save DB_PASSWORD "$(openssl rand -hex 12)"
  ssh-keygen -q -t ed25519 -N '' -C "pmm-perf-$PERF_RUN_ID" -f "$PERF_DIR/key"
  PMM_PERF_SSH_PUBKEY=$(cat "$PERF_DIR/key.pub")
  PERF_SSH_FROM=$(curl -fsS -4 --retry 3 https://checkip.amazonaws.com)
  export PERF_RUN_ID PMM_SERVER_PASSWORD PMM_PERF_SSH_PUBKEY PERF_SSH_FROM
  LINODE_TYPE=g6-dedicated-8 PERF_EXPIRES_HOURS=4 \
    bash "$HERE/start_pmm_server.sh" "percona/pmm-server:$FROM_TAG" >"$PERF_DIR/server"
  PMM_IP=$(sed -n 's/^pmm_ip=//p' "$PERF_DIR/server")
  save PMM_IP "$PMM_IP"
  save FIREWALL_ID "$(sed -n 's/^firewall_id=//p' "$PERF_DIR/server")"
  FROM_VERSION=$(server_version)
  save FROM_VERSION "$FROM_VERSION"
  echo "PMM Server $FROM_VERSION is ready"
}

step_clients() {
  local created
  created=$(linode-cli linodes create --json \
    --type g6-dedicated-16 \
    --region "${LINODE_REGION:-us-east}" \
    --image linode/ubuntu24.04 \
    --label "pmm-perf-clients-$PERF_RUN_ID" \
    --root_pass "$(openssl rand -base64 32)" \
    --authorized_keys "$(cat "$PERF_DIR/key.pub")" \
    --tags pmm-qa-perf --tags "$RUN_TAG" --tags "expires-$(($(date +%s) + 4 * 3600))")
  linode-cli firewalls device-create --type linode --id "$(jq -r '.[0].id' <<<"$created")" "$FIREWALL_ID" >/dev/null
  CLIENT_IP=$(jq -r '.[0].ipv4[0]' <<<"$created")
  save CLIENT_IP "$CLIENT_IP"

  for _ in $(seq 60); do on "$CLIENT_IP" true 2>/dev/null </dev/null && break; sleep 10; done
  tar -C "$HERE" -c clients | on "$CLIENT_IP" 'mkdir -p /root/perf && tar -C /root/perf -x'
  on "$CLIENT_IP" 'curl -fsSL https://get.docker.com | sh >/root/docker-install.log 2>&1' </dev/null
  client_env "percona/pmm-client:$FROM_TAG"
  on "$CLIENT_IP" "bash /root/perf/clients/load.sh start $PERF_CLIENTS" </dev/null
}

measure() { # name of the state variable that keeps the end of the window
  echo "$PERF_WARMUP_MIN min of load, then $PERF_WINDOW_MIN min measured"
  sleep $(((PERF_WARMUP_MIN + PERF_WINDOW_MIN) * 60))
  save "$1" "$(date +%s)"
}

step_upgrade() {
  on "$PMM_IP" "bash /root/run_pmm_server.sh perconalab/pmm-server:$TO_TAG" </dev/null
  TO_VERSION=""
  for _ in $(seq 60); do
    TO_VERSION=$(server_version 2>/dev/null || true)
    [ -n "$TO_VERSION" ] && break
    sleep 10
  done
  [ -n "$TO_VERSION" ] || { echo "PMM Server did not come back after the upgrade" >&2; exit 1; }
  save TO_VERSION "$TO_VERSION"
  client_env "perconalab/pmm-client:$TO_TAG"
  on "$CLIENT_IP" 'bash /root/perf/clients/load.sh upgrade' </dev/null
  echo "PMM Server and the clients are on $TO_VERSION"
}

step_report() {
  export PERF_RUN_ID PERF_CLIENTS PERF_WINDOW_MIN PMM_SERVER_PASSWORD BASELINE_END AFTER_END FROM_VERSION TO_VERSION
  PERF_REPORT="$PERF_DIR/perf-report.json" bash "$HERE/report.sh" "https://$PMM_IP"
  [ "$(jq -r .status "$PERF_DIR/perf-report.json")" = pass ]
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
  server | clients | upgrade | report | evidence | cleanup) "step_$1" ;;
  baseline) measure BASELINE_END ;;
  after) measure AFTER_END ;;
  *) usage ;;
esac
