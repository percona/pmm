#!/usr/bin/env bash
# Compare the load on PMM before and after an upgrade, from PMM's own metrics and QAN API, and write
# the report that ../pages/performance publishes. Called by upgrade_under_load.sh, which sets the environment.
#   report.sh <pmm_url>
set -Eeuo pipefail

url=${1:?usage: report.sh <pmm_url>}
: "${PERF_RUN_ID:?}" "${PMM_SERVER_PASSWORD:?}" "${PERF_CLIENTS:?}" "${PERF_WINDOW_MIN:?}" "${PERF_REPORT:?}"
: "${BASELINE_END:?}" "${AFTER_END:?}" "${FROM_VERSION:?}" "${TO_VERSION:?}"
THRESHOLD_PCT=${PERF_THRESHOLD_PCT:-10}
w=$((PERF_WINDOW_MIN * 60))

pmm() { # curl args...; the password goes on stdin, never argv
  printf 'user = "admin:%s"\n' "$PMM_SERVER_PASSWORD" \
    | curl -ksSf -m 120 --retry 3 --retry-all-errors --config - "$@"
}
# One sample every 15s: the memory of PMM's processes swings by 50% within minutes, and sparse samples alias it.
# A window with gaps gives no values, so its check fails: a client that stopped reporting must not pass on the rest.
window() { # promql end -> [value, ...] of the window that ends there
  pmm -G "$url/prometheus/api/v1/query_range" --data-urlencode "query=$1" \
    --data-urlencode "start=$(($2 - w))" --data-urlencode "end=$2" --data-urlencode step=15 \
    | jq -c --argjson full $((w / 15 + 1)) '[.data.result[0].values[]?[1] | tonumber] | if length < 0.9 * $full then [] else . end'
}
qan_services() { # end -> services with QAN data in the window that ends there
  pmm -X POST -H 'Content-Type: application/json' "$url/v1/qan/metrics:getFilters" \
    -d "$(jq -n --arg f "$(date -u -d "@$(($1 - w))" +%FT%TZ)" --arg t "$(date -u -d "@$1" +%FT%TZ)" \
      '{period_start_from:$f, period_start_to:$t, main_metric_name:"query_time"}')" \
    | jq -c '[[.labels.service_name.name[]?.value | select(startswith("pc-"))] | length]'
}

# name|unit|gate|promql. "all" fails below one per client, "growth" fails above the threshold, or above its own.
# "kept" is growth of the 10th percentile, the memory left after a garbage collection: the average moved by 31% from collections alone.
# pmm-managed gets 25%: even what it keeps moved by 9% between two windows on the same version.
CHECKS='nodes_reporting|count|all|count(count by (node_name) (rate(node_cpu_seconds_total{node_name=~"pc-.*",mode="idle"}[2m])))
services_up|count|all|count(count by (service_name) ({__name__=~"mysql_up|pg_up|mongodb_up",service_name=~"pc-.*"} == 1))
server_cpu_cores|cores|growth|sum(rate(node_cpu_seconds_total{node_name="pmm-server",mode!~"idle|iowait|steal"}[2m]))
server_memory_used_bytes|bytes|growth|node_memory_MemTotal_bytes{node_name="pmm-server"} - node_memory_MemAvailable_bytes{node_name="pmm-server"}
pmm_managed_rss_bytes|bytes|kept:25|sum(process_resident_memory_bytes{job="pmm-managed"})
victoriametrics_rss_bytes|bytes|kept|sum(process_resident_memory_bytes{job="victoriametrics"})
qan_api2_rss_bytes|bytes|kept|sum(process_resident_memory_bytes{job="qan-api2"})'
# The average client: max per node, because every exporter is scraped by up to three jobs.
for e in node_exporter mysqld_exporter postgres_exporter mongodb_exporter vmagent; do
  CHECKS+="
${e}_rss_bytes|bytes|growth|avg(max by (node_name) (process_resident_memory_bytes{job=~\"$e.*\",node_name=~\"pc-.*\"}))
${e}_cpu_cores|cores|growth|avg(max by (node_name) (rate(process_cpu_seconds_total{job=~\"$e.*\",node_name=~\"pc-.*\"}[2m])))"
done

checks='[]'
add() { # name unit gate baseline-values after-values
  checks=$(jq -c --arg n "$1" --arg u "$2" --arg g "$3" --argjson b "$4" --argjson a "$5" \
    --argjson clients "$PERF_CLIENTS" --argjson limit "$THRESHOLD_PCT" '
    def level: if length == 0 then null elif $g | startswith("kept") then sort[length / 10 | floor] else add / length end;
    ($b | level) as $ba | ($a | level) as $aa
    | (if $g != "all" and $ba != null and $aa != null and $ba > 0 then ($aa - $ba) / $ba * 100 else null end) as $dev
    | . + [{name:$n, unit:$u, baseline:$ba, after:$aa, deviation_pct:($dev | if . then . * 10 | round / 10 else . end),
        ok:(if $ba == null or $aa == null then false
            elif $g == "all" then (($b + $a) | min) >= $clients
            else $dev != null and $dev <= ($g | split(":")[1] // $limit | tonumber) end)}]' <<<"$checks")
}
while IFS='|' read -r name unit gate promql; do
  add "$name" "$unit" "$gate" "$(window "$promql" "$BASELINE_END")" "$(window "$promql" "$AFTER_END")"
done <<<"$CHECKS"
add qan_services_reporting count all "$(qan_services "$BASELINE_END")" "$(qan_services "$AFTER_END")"

jq -n --arg id "$PERF_RUN_ID" --arg date "$(date -u +%FT%TZ)" --argjson scale "$PERF_CLIENTS" \
  --arg from "$FROM_VERSION" --arg to "$TO_VERSION" --argjson limit "$THRESHOLD_PCT" --argjson checks "$checks" '
  ([$checks[] | select(.ok | not) | .name]) as $bad
  | {run_id:$id, date:$date, scale:$scale, server:{from:$from, to:$to}, client_version:$to,
     status:(if $bad == [] then "pass" else "fail" end), deviation_threshold_pct:$limit,
     summary:(if $bad == [] then "all checks passed" else "failed: " + ($bad | join(", ")) end),
     checks:$checks}' >"$PERF_REPORT"

jq -r '"\(.status): \(.scale) clients, \(.server.from) -> \(.server.to), \(.summary)",
  (.checks[] | "\(if .ok then "ok  " else "FAIL" end) \(.name): \(.baseline) -> \(.after) \(.unit)\(if .deviation_pct == null then "" else " (\(.deviation_pct)%)" end)")' "$PERF_REPORT"
