#!/usr/bin/env bash
# Usage: prepare-gh-runner.sh [--apt-only | port ...]   (default ports: 80 443)
# PMM Server is published on 127.0.0.1 here (PMM_BIND_ADDRESS, exported to later steps), so only a
# wildcard or 127.0.0.1 listener blocks it. Exits non-zero only when such a listener stays.
set -uo pipefail

if [ "${1:-}" = --apt-only ]; then
  set --
elif [ $# -eq 0 ]; then
  set -- 80 443
fi

add_fallback_mirrors() {
  local list=$1 uri n
  shift
  [ -f "$list" ] || return 0
  n=$(awk -F'priority:' 'NF > 1 && $2 + 0 > max { max = $2 + 0 } END { print max + 0 }' "$list")
  for uri in "$@"; do
    grep -q "^$uri" "$list" && continue
    n=$((n + 1))
    printf '%s\tpriority:%s\n' "$uri" "$n" | sudo tee -a "$list" >/dev/null
    echo "$list $uri" | sudo tee -a /etc/apt/apt-mirrors.fallback >/dev/null
  done
}

setup_apt() {
  local ports_list=/etc/apt/apt-mirrors-ports.txt sources
  sudo install -m 0755 "$(dirname "$0")/apt-get-wrapper.sh" /usr/local/sbin/apt-get

  # arm64 images read ports.ubuntu.com directly, with no failover list to extend.
  sources=$(sudo grep -rlE 'https?://ports\.ubuntu\.com/ubuntu-ports' /etc/apt/sources.list /etc/apt/sources.list.d 2>/dev/null)
  if [ -n "$sources" ]; then
    printf 'http://ports.ubuntu.com/ubuntu-ports/\tpriority:1\n' | sudo tee "$ports_list" >/dev/null
    # shellcheck disable=SC2086 # one path per line, none with spaces
    sudo sed -i -E "s#https?://ports\.ubuntu\.com/ubuntu-ports/?([[:space:]]|\$)#mirror+file:$ports_list\1#" $sources
  fi

  add_fallback_mirrors /etc/apt/apt-mirrors.txt http://mirrors.mit.edu/ubuntu/ https://mirrors.ocf.berkeley.edu/ubuntu/
  add_fallback_mirrors "$ports_list" http://mirrors.mit.edu/ubuntu-ports/ https://mirrors.ocf.berkeley.edu/ubuntu-ports/

  echo "apt-get as root resolves to $(sudo sh -c 'command -v apt-get')"
  sudo cat /etc/apt/apt-mirrors.txt "$ports_list" 2>/dev/null
}

all_listeners() { sudo ss -Hltnp "sport = :$1" 2>/dev/null; }

# The runner agent's egress proxy holds 127.0.0.2:443 on some images; that only collides with a wildcard bind.
# shellcheck disable=SC2016 # awk program
other_loopback='{ a = $4; sub(/:[0-9]+$/, "", a) }
  { other = (a ~ /^127\./ || a ~ /^\[::ffff:127\./ || a == "[::1]") && a != "127.0.0.1" && a != "[::ffff:127.0.0.1]" }'
listeners() { all_listeners "$1" | awk "$other_loopback"' !other'; }
other_loopback_listeners() { all_listeners "$1" | awk "$other_loopback"' other'; }
listener_pids() { listeners "$1" | grep -o 'pid=[0-9]*' | cut -d= -f2 | sort -u; }

# Killing these ends the job or takes the container engine down with it.
is_protected() {
  case "$(ps -o comm= -p "$1" 2>/dev/null)" in
    dockerd | containerd | podman | systemd) return 0 ;;
  esac
  case "$(ps -o args= -p "$1" 2>/dev/null)" in
    *Runner.Listener* | *Runner.Worker* | *hosted-compute-agent* | *provjobd* | /opt/hca/*) return 0 ;;
  esac
  return 1
}

is_protected_unit() {
  case "$1" in
    docker.* | containerd.* | podman* | user@* | egress-outbound-proxy.*) return 0 ;;
  esac
  return 1
}

remove_publishers() {
  local port=$1 engine ids
  for engine in "sudo docker" "sudo podman" podman; do
    ids=$($engine ps -q --filter "publish=$port" 2>/dev/null)
    [ -n "$ids" ] || continue
    $engine ps -a --filter "publish=$port"
    # shellcheck disable=SC2086 # one id per word
    $engine rm -f $ids >/dev/null
  done
}

stop_holder() {
  local port=$1 pid=$2 unit sock
  ps -o pid=,ppid=,user=,lstart=,args= -p "$pid"
  if [ "$pid" = 1 ]; then
    # systemd holds the socket for a socket-activated service.
    for sock in $(systemctl list-sockets --all --no-legend 2>/dev/null | awk -v p=":$port" '$1 ~ p"$" {print $2}'); do
      echo "socket unit: $sock"
      is_protected_unit "$sock" && { echo "::error::Port $port belongs to $sock; leaving it alone."; return 1; }
      sudo systemctl stop "$sock" "${sock%.socket}.service" || true
    done
    return 0
  fi
  if is_protected "$pid"; then
    echo "::error::Port $port belongs to a runner, runner-agent or container engine process (pid $pid); leaving it alone."
    return 1
  fi
  unit=$(ps -o unit= -p "$pid" 2>/dev/null | tr -d ' ')
  echo "systemd unit: ${unit:-none}"
  case "$unit" in
    *.service) is_protected_unit "$unit" || sudo systemctl stop "${unit%.service}.socket" "$unit" 2>/dev/null || true ;;
  esac
  sudo kill "$pid" 2>/dev/null || true
}

free_port() {
  local port=$1 pid i other
  other=$(other_loopback_listeners "$port")
  [ -z "$other" ] || echo "::notice::Port $port is held on another loopback address, which does not block 127.0.0.1: $other"
  [ -n "$(listeners "$port")" ] || return 0

  echo "::warning::Host port $port is already bound on this runner; freeing it before PMM Server starts."
  listeners "$port"
  remove_publishers "$port"
  for pid in $(listener_pids "$port"); do
    stop_holder "$port" "$pid" || return 1
  done

  for i in $(seq 1 15); do
    [ -n "$(listeners "$port")" ] || { echo "Host port $port is free."; return 0; }
    if [ "$i" = 5 ]; then
      for pid in $(listener_pids "$port"); do
        [ "$pid" = 1 ] || is_protected "$pid" || sudo kill -9 "$pid" 2>/dev/null
      done
    fi
    sleep 2
  done
  echo "::error::Host port $port is still bound after 30 s:"
  listeners "$port"
  return 1
}

setup_apt

rc=0
for port in "$@"; do
  free_port "$port" || rc=1
done
if [ $# -gt 0 ] && [ -n "${GITHUB_ENV:-}" ]; then
  echo PMM_BIND_ADDRESS=127.0.0.1 >>"$GITHUB_ENV"
fi
exit "$rc"
