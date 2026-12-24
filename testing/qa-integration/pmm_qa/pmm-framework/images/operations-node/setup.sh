#!/usr/bin/env bash
#
# images/operations-node/setup.sh -- hosts for the Operations for MongoDB tests: empty
# install targets, and fault nodes that each break a scan or an install one way.

# The faults the Operations e2e tests expect, one node each. The db- faults
# need a mongod, so they run the PSMDB image; the others are empty Rocky hosts.
readonly OPERATIONS_HOST_FAULTS=(crash hang silent no-pypi no-python mongod-present port-busy low-disk no-repo)
readonly OPERATIONS_DB_FAULTS=(db-auth db-down)

# Targets operations-rocky-N and operations-ubuntu-N, labelled operations_e2e_target=install,
# and a node operations-fault-FAULT per fault, labelled operations_e2e_fault=FAULT. A scan
# connects to a node at its name, so each registers under its container name, without the shard.
setup_operations_nodes() {
  local client rocky ubuntu faults fault psmdb_image='' tarball='' i
  local -a nodes=() db_nodes=() fault_list=() earlier=()
  local -A seen=()
  client=$(resolved_client_version OPERATIONS_NODES DB_CONFIG)
  [[ $client == http* ]] ||
    die "OPERATIONS_NODES installs PMM Client from a tarball (the Ubuntu targets have no dnf, the no-repo node no repository): use a tarball CLIENT_VERSION, not '$client'."
  rocky=$(resolve_value OPERATIONS_NODES ROCKY_TARGETS DB_CONFIG)
  ubuntu=$(resolve_value OPERATIONS_NODES UBUNTU_TARGETS DB_CONFIG)
  faults=$(resolve_value OPERATIONS_NODES FAULTS DB_CONFIG)
  faults=${faults,,}

  for i in "ROCKY_TARGETS=$rocky" "UBUNTU_TARGETS=$ubuntu"; do
    [[ ${i#*=} =~ ^[0-9]$ ]] || die "OPERATIONS_NODES ${i%%=*} must be a number from 0 to 9, got '${i#*=}'."
  done
  case $faults in
    all) fault_list=("${OPERATIONS_HOST_FAULTS[@]}" "${OPERATIONS_DB_FAULTS[@]}") ;;
    none) ;;
    *) IFS=+ read -ra fault_list <<<"$faults" ;;
  esac
  for ((i = 1; i <= rocky; i++)); do
    nodes+=("operations-rocky-$i")
  done
  for ((i = 1; i <= ubuntu; i++)); do
    nodes+=("operations-ubuntu-$i")
  done
  for fault in "${fault_list[@]}"; do
    if [[ -z $fault || -v "seen[$fault]" ]]; then
      continue
    fi
    seen[$fault]=1
    if [[ " ${OPERATIONS_DB_FAULTS[*]} " == *" $fault "* ]]; then
      db_nodes+=("operations-fault-$fault")
    elif [[ " ${OPERATIONS_HOST_FAULTS[*]} " == *" $fault "* ]]; then
      nodes+=("operations-fault-$fault")
    else
      die "OPERATIONS_NODES has no fault '$fault'. FAULTS is all, none, or faults joined by + from:" \
        "${OPERATIONS_HOST_FAULTS[*]} ${OPERATIONS_DB_FAULTS[*]}."
    fi
  done
  ((${#nodes[@]} + ${#db_nodes[@]} > 0)) || die 'OPERATIONS_NODES has no node to start: no targets and FAULTS=none.'

  if [[ " ${nodes[*]} " == *' operations-rocky-'* || " ${nodes[*]} " == *' operations-fault-'* ]]; then
    step 'Prepare image pmm-qa/operations-node:rocky9' ensure_image operations-node rocky9
  fi
  if ((ubuntu > 0)); then
    step 'Prepare image pmm-qa/operations-node:ubuntu24.04' ensure_image operations-node ubuntu24.04
  fi
  if ((${#db_nodes[@]} > 0)); then
    psmdb_image=psmdb:$(resolved_version PSMDB_VERSION PSMDB '')-ol9
    step "Prepare image pmm-qa/$psmdb_image" ensure_image psmdb "${psmdb_image#psmdb:}"
  fi
  tarball=$(fetch_client_tarball "$client") || die "Could not fetch $client."
  ensure_pmm_network
  nodes+=("${db_nodes[@]}")
  # Also those of an earlier run that started more targets or faults.
  mapfile -t earlier < <(docker ps -aq --filter label=pmm-qa.engine=operations-nodes)
  # Tests pick nodes by their labels in PMM, so a node whose container goes must leave the inventory too.
  for i in "${earlier[@]}"; do
    docker exec "$i" pmm-admin unregister --force >/dev/null 2>&1 ||
      log_warn "Could not unregister the PMM node of container $i; it stays in the inventory."
  done
  fresh_containers "${nodes[@]}" "${earlier[@]}"
  step 'Start the nodes and apply their faults' each_node nodes operations_start
  step 'Attach PMM Client' each_node nodes operations_attach
  report_agent_status "${nodes[@]}"
}

# Faults go in before PMM Client, so no scan sees the node healthy; db-down needs its exporter first.
operations_start() {
  local node=$1 fault=${1#operations-fault-} image=pmm-qa/operations-node:rocky9 label
  local -a run=()
  label=operations_e2e_fault=$fault
  case $node in
    operations-rocky-*) label=operations_e2e_target=install fault='' ;;
    operations-ubuntu-*) label=operations_e2e_target=install fault='' image=pmm-qa/operations-node:ubuntu24.04 ;;
    operations-fault-db-*)
      image=pmm-qa/$psmdb_image
      run=(--volume "$QA_INTEGRATION_ROOT/pmm_psmdb-pbm_setup/conf/mongod-standalone:/etc/mongod")
      ;;
  esac
  case $fault in
    low-disk) run+=(--tmpfs /var/lib/mongo:size=1g) ;;
    no-repo) run+=(--add-host repo.percona.com:127.0.0.1) ;;
  esac
  # pmm-agent setup reads the custom labels from the container's environment.
  must docker run --detach --name "$node" --hostname "$node" --label pmm-qa.engine=operations-nodes --network pmm-qa \
    --env "PMM_AGENT_SETUP_CUSTOM_LABELS=$label" "${run[@]}" "${SYSTEMD_RUN[@]}" --privileged "$image" >/dev/null
  # Ubuntu's systemd empties /tmp while it boots, and the PMM Client tarball is copied there.
  # shellcheck disable=SC2016 # expanded by the container's shell
  retry 60 "systemd boot on $node" docker exec "$node" sh -c \
    'state=$(systemctl is-system-running --wait 2>/dev/null); [ "$state" = running ] || [ "$state" = degraded ]' >/dev/null
  case $fault in
    crash | hang | silent) must docker exec "$node" sh -c "echo $fault >/etc/pmm-qa-scan-fault" ;;
    no-pypi)
      must docker exec "$node" sh -c \
        'printf "%s\n" "[global]" "index-url = http://127.0.0.1:9/simple" "timeout = 3" "retries = 0" >/etc/pip.conf'
      ;;
    no-python) must docker exec "$node" mv /usr/bin/python3 /usr/bin/python3.moved ;;
    mongod-present)
      must docker exec "$node" sh -ceu \
        'printf "%s\n" "#!/bin/sh" "echo db version v7.0.43-23" >/usr/local/bin/mongod; chmod 755 /usr/local/bin/mongod'
      ;;
    port-busy) must docker exec --detach "$node" python3 -m http.server 27017 ;;
    db-auth | db-down) operations_db_node "$node" "$fault" ;;
  esac
}

# A standalone mongod with the PSMDB setups' users and the .mongodb_uri a scan reads,
# which for db-auth holds a wrong password.
operations_db_node() {
  local node=$1 fault=$2
  psmdb_wait_mongod "$node"
  psmdb_mask_pbm_agent "$node"
  psmdb_standalone_users "$node"
  psmdb_operations_node "$node" 9
  if [[ $fault == db-auth ]]; then
    must docker exec "$node" sh -ceu "umask 077; echo mongodb://pmm:not-the-password@$node:27017 >/root/.mongodb_uri"
  fi
}

operations_attach() {
  local node=$1
  attach_pmm_client "$node" "$client" "$tarball" /var/log/pmm-agent.log "$node"
  # The tarball and its unpacked copy take about 600 MB a node.
  must docker exec "$node" rm -rf /tmp/pmm-client /tmp/pmm-client.tar.gz
  if [[ $node == operations-fault-db-* ]]; then
    pmm_register "$node" pmm-admin add mongodb --username=pmm --password=pmmpass "--host=$node" --port=27017 \
      "--cluster=$node" "$node"
    wait_exporters "$node" /var/log/pmm-agent.log mongodb_exporter
  else
    wait_exporters "$node" /var/log/pmm-agent.log
  fi
  if [[ $node == *-db-down ]]; then
    must docker exec "$node" pkill -STOP -x mongod
  fi
}
