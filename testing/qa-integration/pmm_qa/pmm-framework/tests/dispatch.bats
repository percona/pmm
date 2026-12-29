#!/usr/bin/env bats

load helpers/test_helper

# pcsm-1 holds the HA lease until it is stopped; a freed lease goes to the
# lowest-numbered instance whose last pkill came before its last start.
pcsm_lease_holder() {
  local lease=$BATS_TEST_TMPDIR/pcsm.lease node
  if [[ ! -s $lease ]]; then
    printf pcsm-1
  elif [[ $(<"$lease") == none ]]; then
    for node in pcsm-1 pcsm-2 pcsm-3; do
      if awk -v n="$node" '$0 == "exec --detach " n " sh -c exec pcsm >>/var/log/pcsm.log 2>&1" { up = 1 }
        $0 == "exec " n " pkill -x pcsm" { up = 0 } END { exit !up }' "$DOCKER_CALLS"; then
        printf '%s' "$node" >"$lease"
        break
      fi
    done
    cat "$lease"
  else
    cat "$lease"
  fi
}

# Records every docker call and answers the readiness probes the setups poll,
# so a setup runs end to end without a daemon.
stub_prebaked_docker() {
  DOCKER_CALLS=$BATS_TEST_TMPDIR/docker.calls
  : >"$DOCKER_CALLS"
  # shellcheck disable=SC2329,SC2317
  timeout() { shift; "$@"; }
  # shellcheck disable=SC2329,SC2317
  sudo() { printf 'sudo %s\n' "$*" >>"$DOCKER_CALLS"; }
  # shellcheck disable=SC2329,SC2317
  docker() {
    printf '%s\n' "$*" >>"$DOCKER_CALLS"
    # Each container's stdin goes to stdin/NAME: parallel nodes would interleave in one file.
    if [[ $1 == exec && ($2 == -i || $2 == --interactive) ]]; then
      local arg
      for arg in "${@:3}"; do
        [[ $arg == -* || $arg == root || $arg == *=* ]] || break
      done
      mkdir -p "$BATS_TEST_TMPDIR/stdin"
      cat >>"$BATS_TEST_TMPDIR/stdin/$arg"
    fi
    if [[ $1 == compose && ${5:-} == */compose.yml ]]; then
      cp "$5" "$BATS_TEST_TMPDIR/override.yml"
      printf '%s' "$5" >"$BATS_TEST_TMPDIR/override.path"
    fi
    case "$*" in
      # Nomad companions and MySQL 5.7 run without systemd.
      *'test -d /run/systemd/system'*)
        [[ $* != *nomad_agent_* && $* != *mysql_pmm_5_7_* ]]
        return
        ;;
      'exec rs'*' pmm-admin --version')
        [[ ${PMM_ADMIN_VERSION:-} != fail ]] || return 1
        printf 'ProjectName: pmm-admin\nVersion: %s\n' "${PMM_ADMIN_VERSION:-3.11.0}"
        ;;
      *'patronictl -c /patroni.yml list'*)
        printf '| %s | %s:5432 | %s | %s | 1 |\n' pdpgsql_pmm_patroni_17_1 x Leader running \
          pdpgsql_pmm_patroni_17_2 x Replica streaming pdpgsql_pmm_patroni_17_3 x Replica streaming
        ;;
      *pg_stat_replication*) printf '1\n' ;;
      *'pmm-admin status'*)
        printf 'Connected : true\n%s\n' 'mysqld_exporter Running' 'mysqld_exporter Running' \
          'mysqld_exporter Running' 'proxysql_exporter Running' 'mongodb_exporter Running' 'valkey_exporter Running' 'postgres_exporter Running' "node_exporter ${NODE_EXPORTER_STATE:-Running}"
        ;;
      *'REPLICA STATUS'* | *'SLAVE STATUS'*)
        printf '%s_IO_Running: Yes\n%s_SQL_Running: Yes\n' Replica Replica Slave Slave
        ;;
      'ps --format {{.Ports}}') printf '%s\n' "${PUBLISHED_PORTS:-}" ;;
      *replication_group_members*) printf '3\n' ;;
      *isWritablePrimary* | *'rs.status()'* | *ismaster* | *\$listSearchIndexes* | *\$vectorSearch*) printf 'true\n' ;;
      *'cluster info'*) printf 'cluster_state:ok\n' ;;
      # A node whose image lacks python3 builds a venv only once dnf has installed it.
      *'python3 -m venv'*)
        [[ ${OPERATIONS_PYTHON:-present} == present ]] || grep -q "^exec --user root $4 dnf install" "$DOCKER_CALLS"
        return
        ;;
      *'db.hello().setName + " " + db.version()'*)
        [[ ${PSMDB_SOURCE_PROBE-rs 8.0.32-14} != none ]] || return 1
        printf '%s\n' "${PSMDB_SOURCE_PROBE-rs 8.0.32-14}"
        ;;
      *'checkpoints.findOne({ _id: "pcsm" })'*)
        if [[ ${PCSM_CHECKPOINT:-finished} == finished ]]; then printf 'true\n'; else printf 'false\n'; fi
        ;;
      'exec pcsm-'[1-3]' pkill -x pcsm')
        if [[ $2 == "$(pcsm_lease_holder)" ]]; then printf none >"$BATS_TEST_TMPDIR/pcsm.lease"; fi
        ;;
      'exec pcsm-'[1-3]' curl -fsS http://127.0.0.1:2242/metrics')
        printf '%s\n' '# TYPE percona_clustersync_mongodb_ha_active gauge' \
          "percona_clustersync_mongodb_ha_active $([[ $2 == "$(pcsm_lease_holder)" ]] && echo 1 || echo 0)"
        ;;
      *information_schema.engines* | *'testdb.testdb WHERE'*) printf '1\n' ;;
      'ps -aq --filter label=pmm-qa.engine=operations-nodes')
        [[ ${OPERATIONS_EARLIER:-} != unlistable ]] || return 1
        [[ -z ${OPERATIONS_EARLIER:-} ]] || tr ' ' '\n' <<<"$OPERATIONS_EARLIER"
        ;;
      'exec '*'-gone pmm-admin unregister --force') return 1 ;;
    esac
  }
}

@test "PS GR runs three prebaked nodes and registers them as the playbook did" {
  local database_runs
  stub_prebaked_docker
  parse_database_spec 'ps=8.4,SETUP_TYPE=gr,QUERY_SOURCE=slowlog'
  GLOBAL_CLIENT_VERSION=3-dev-latest
  CLIENT_DEBUG=true
  NOMAD=true
  dispatch_setup

  [[ $(grep -c '^run --detach --name ps_pmm_gr_8_4_[123] ' "$DOCKER_CALLS") -eq 3 ]]
  grep -q -- '--name ps_pmm_gr_8_4_3 .*--volume ps_pmm_gr_8_4_3_pmm:/usr/local/percona/pmm --volume ps_pmm_gr_8_4_3_tmp:/tmp .*--publish 3308:3306 --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock pmm-qa/ps:8.4$' "$DOCKER_CALLS"
  grep -q '^server-id=3$' "$BATS_TEST_TMPDIR/stdin/ps_pmm_gr_8_4_3"
  grep -q '^exec -i ps_pmm_gr_8_4_3 sh -c cat >/etc/my.cnf.d/zz-pmm-qa.cnf$' "$DOCKER_CALLS"
  [[ $(grep -c 'mysqld --initialize-insecure --user=mysql; systemctl enable -q --now mysqld' "$DOCKER_CALLS") -eq 3 ]]
  database_runs=$(grep '^run --detach --name ps_pmm_gr_8_4_[123] ' "$DOCKER_CALLS")
  [[ $database_runs != *--privileged* ]]
  [[ $(grep -c '^run --detach --name nomad_agent_[0-9]* ' "$DOCKER_CALLS") -eq 3 ]]
  grep -q -- '^run --detach --name nomad_agent_[0-9]* .*--label pmm-qa.parent=ps_pmm_gr_8_4_3 --network container:ps_pmm_gr_8_4_3 --pid container:ps_pmm_gr_8_4_3 --volumes-from ps_pmm_gr_8_4_3 --privileged --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --entrypoint sleep pmm-qa/ps:8.4 infinity$' "$DOCKER_CALLS"
  grep -q '^loose-group-replication-group-seeds=ps_pmm_gr_8_4_1:34061,ps_pmm_gr_8_4_2:34061,ps_pmm_gr_8_4_3:34061$' "$BATS_TEST_TMPDIR/stdin/ps_pmm_gr_8_4_2"
  grep -q 'START GROUP_REPLICATION' "$DOCKER_CALLS"
  [[ $(grep -c 'SET GLOBAL log_slow_rate_limit=1' "$DOCKER_CALLS") -eq 3 ]]
  [[ $(grep -Fc 'enable-only pmm3-client experimental && dnf install -y pmm-client' "$DOCKER_CALLS") -eq 3 ]]
  grep -q -- '^exec --user root nomad_agent_[0-9]* pmm-agent setup .*--server-address=pmm-server:8443 .*--force --debug ps_pmm_gr_8_4_2 container ps_pmm_gr_8_4_2$' "$DOCKER_CALLS"
  [[ $(grep -c '^exec --user root nomad_agent_[0-9]* sh -c tr -d - </proc/sys/kernel/random/uuid >/etc/machine-id$' "$DOCKER_CALLS") -eq 3 ]]
  grep -Eq -- '^exec ps_pmm_gr_8_4_1 pmm-admin add mysql --query-source=slowlog --username=root --password=GRgrO9301RuF --environment=ps-gr-dev --cluster=ps-gr-dev-cluster --replication-set=ps-gr-replication --debug ps_pmm_gr_8_4_1_[0-9]+ 127\.0\.0\.1:3306$' "$DOCKER_CALLS"
  [[ $(grep -c '^exec --detach --user root nomad_agent_[0-9]* sh -c' "$DOCKER_CALLS") -eq 3 ]]
}

@test "a second PS topology publishes past the ports the first one holds" {
  stub_prebaked_docker
  PUBLISHED_PORTS=$'0.0.0.0:3306->3306/tcp, [::]:3306->3306/tcp\n0.0.0.0:3307->3306/tcp, [::]:3307->3306/tcp\n0.0.0.0:33060->33060/tcp'
  parse_database_spec 'ps=8.4,SETUP_TYPE=gr'
  dispatch_setup

  grep -q -- '--name ps_pmm_gr_8_4_1 .*--publish 3308:3306 ' "$DOCKER_CALLS"
  grep -q -- '--name ps_pmm_gr_8_4_3 .*--publish 3310:3306 ' "$DOCKER_CALLS"
}

@test "PS 5.7 replication uses the 5.7 statements and publishes no port" {
  stub_prebaked_docker
  parse_database_spec 'ps=5.7,SETUP_TYPE=replication'
  dispatch_setup

  [[ $(grep -c '^run --detach --name ps_pmm_replication_5_7_[12] ' "$DOCKER_CALLS") -eq 2 ]]
  [[ $(grep -c -- '--publish' "$DOCKER_CALLS") -eq 0 ]]
  grep -q '^log-slave-updates=ON$' "$BATS_TEST_TMPDIR/stdin/ps_pmm_replication_5_7_2"
  grep -q "CHANGE MASTER TO MASTER_HOST='ps_pmm_replication_5_7_1'" "$DOCKER_CALLS"
  grep -Eq -- '--environment=ps-replication-dev --cluster=ps-replication-dev-cluster --replication-set=ps-async-replication --debug ps_pmm_replication_5_7_2_[0-9]+ ' "$DOCKER_CALLS"
  [[ $(grep -c -- '--replica-parallel-workers' "$DOCKER_CALLS") -eq 0 ]]
}

@test "PS replication applies the playbook's replica settings and names nodes with SHARD_NAME" {
  stub_prebaked_docker
  SHARD_NAME=nightly
  parse_database_spec 'ps=8.4,SETUP_TYPE=replication'
  dispatch_setup

  local primary=$BATS_TEST_TMPDIR/stdin/ps_pmm_replication_8_4_1 replica=$BATS_TEST_TMPDIR/stdin/ps_pmm_replication_8_4_2
  grep -q '^sync-binlog=1$' "$primary"
  [[ $(grep -c '^replica-parallel-workers' "$primary") -eq 0 ]]
  grep -q '^disabled-storage-engines=MyISAM,BLACKHOLE,FEDERATED,ARCHIVE,MEMORY$' "$replica"
  [[ $(grep -A2 '^replica-parallel-workers=4$' "$replica" | tr '\n' ' ') == 'replica-parallel-workers=4 replica-preserve-commit-order=ON replica-parallel-type=LOGICAL_CLOCK ' ]]
  grep -q -- ' ps_pmm_replication_8_4_2 container ps_pmm_replication_8_4_2-nightly$' "$DOCKER_CALLS"
}

@test "single PS honours MY_ROCKS and skips encryption on a client older than 3.7" {
  stub_prebaked_docker
  parse_database_spec 'ps=8.0,MY_ROCKS=true,ENCRYPTED_CLIENT_CONFIG=true,CLIENT_VERSION=3.6.0'
  dispatch_setup

  grep -q -- '--name ps_pmm_8_0_1 .*--publish 3306:3306 --cgroupns=host .* pmm-qa/ps:8.0$' "$DOCKER_CALLS"
  grep -q '^exec -e MYSQL_PWD=GRgrO9301RuF ps_pmm_8_0_1 ps-admin --enable-rocksdb -uroot$' "$DOCKER_CALLS"
  grep -q -- '--name ps_pmm_8_0_1 --hostname ps_pmm_8_0_1 --user root ' "$DOCKER_CALLS"
  grep -q '^user=mysql$' "$BATS_TEST_TMPDIR/stdin/ps_pmm_8_0_1"
  [[ $(grep -c 'mysql-sockets' "$DOCKER_CALLS") -eq 0 ]]
  grep -Fq 'pmm3-client release && dnf install -y pmm-client-3.6.0' "$DOCKER_CALLS"
  [[ $(grep -c 'openssl genpkey' "$DOCKER_CALLS") -eq 0 ]]
  grep -Eq -- '--environment=ps-dev --cluster=ps-single-dev-cluster --debug ps_pmm_8_0_1_[0-9]+ ' "$DOCKER_CALLS"
  [[ $(grep -c 'nomad_agent_' "$DOCKER_CALLS") -eq 0 ]]
  grep -Fq "'ExecStart=/usr/local/percona/pmm/bin/pmm-agent --config-file=/usr/local/percona/pmm/config/pmm-agent.yaml' 'Restart=on-failure'" "$DOCKER_CALLS"
  grep -q "'StandardOutput=append:/tmp/pmm-agent.log'" "$DOCKER_CALLS"
  [[ $(grep -c '^exec --detach --user root ps_pmm_8_0_1 sh -c' "$DOCKER_CALLS") -eq 0 ]]
}

@test "PS rejects what it cannot provision before touching docker" {
  stub_prebaked_docker
  local spec
  for spec in 'ps,SETUP_TYPE=bogus' 'ps,NODES_COUNT=two'; do
    parse_database_spec "$spec"
    run dispatch_setup
    [[ $status -ne 0 ]]
  done
  [[ ! -s $DOCKER_CALLS ]]
}

@test "parallel setups can fetch the same client tarball at once" {
  # shellcheck disable=SC2329,SC2317
  curl() {
    local out
    while (($#)); do
      if [[ $1 == -o ]]; then out=$2; fi
      shift
    done
    sleep 0.3
    printf 'tarball\n' >"$out"
  }
  (fetch_client_tarball https://example.test/pmm-client.tar.gz >/dev/null) &
  local first=$!
  (fetch_client_tarball https://example.test/pmm-client.tar.gz >/dev/null) &
  local second=$!
  wait "$first"
  wait "$second"
  [[ $(cat "$XDG_CACHE_HOME"/pmm-framework/pmm-client-*.tar.gz) == tarball ]]
}

@test "a client tarball download cut off mid-transfer is retried" {
  # shellcheck disable=SC2329,SC2317
  curl() {
    local out retry_all=0
    while (($#)); do
      case $1 in
        -o) out=$2 ;;
        --retry-all-errors) retry_all=1 ;;
      esac
      shift
    done
    # Real curl's --retry never reruns exit 18 (partial file) on its own.
    ((retry_all)) || return 18
    printf 'tarball\n' >"$out"
  }
  run fetch_client_tarball https://example.test/pmm-client.tar.gz
  [[ $status -eq 0 ]]
  [[ $(cat "$output") == tarball ]]
}

@test "a slow S3 connection is dropped, and a slow link still gets its tarball" {
  local link_speed=117760 floors=$BATS_TEST_TMPDIR/floors
  # shellcheck disable=SC2329,SC2317
  curl() {
    local out floor
    while (($#)); do
      case $1 in
        -o) out=$2 ;;
        --speed-limit) floor=$2 ;;
      esac
      shift
    done
    printf '%s ' "$floor" >>"$floors"
    ((link_speed >= floor)) || return 28
    printf 'tarball\n' >"$out"
  }
  run fetch_client_tarball https://s3.us-east-2.amazonaws.com/pmm-build-cache/slow.tar.gz
  [[ $status -eq 0 ]]
  [[ $(cat "$output") == tarball ]]
  [[ $(cat "$floors") == '1048576 51200 ' ]]

  : >"$floors"
  link_speed=10485760
  run fetch_client_tarball https://s3.us-east-2.amazonaws.com/pmm-build-cache/fast.tar.gz
  [[ $status -eq 0 ]]
  [[ $(cat "$floors") == '1048576 ' ]]

  : >"$floors"
  run fetch_client_tarball https://downloads.percona.com/pmm-client.tar.gz
  [[ $status -eq 0 ]]
  [[ $(cat "$floors") == '51200 ' ]]
}

@test "retry_on stops on an unmatched error and reports short output whole" {
  # shellcheck disable=SC2329,SC2317
  sleep() { :; }
  run retry_on 'flaky' 3 'the probe' sh -c 'echo "no such thing" >&2; exit 1'
  [[ $status -ne 0 ]]
  [[ $output == *'Gave up on the probe after 1 attempt(s); last output: no such thing'* ]]

  run retry 3 'the probe' sh -c 'echo flaky; exit 1'
  [[ $output == *'after 3 attempt(s); last output: flaky'* ]]
}

@test "retry reruns any failure until the command succeeds" {
  # shellcheck disable=SC2329,SC2317
  sleep() { :; }
  fails_twice() {
    local n
    n=$(($(cat "$1" 2>/dev/null || echo 0) + 1))
    echo "$n" >"$1"
    if ((n < 3)); then
      echo 'not ready yet'
      return 1
    fi
    echo ready
  }
  run retry 5 'the probe' fails_twice "$BATS_TEST_TMPDIR/attempts"
  [[ $status -eq 0 ]]
  [[ $output == ready ]]
  [[ $(cat "$BATS_TEST_TMPDIR/attempts") -eq 3 ]]
}

@test "pmm_register retries a connection check that times out while the database starts" {
  DOCKER_CALLS=$BATS_TEST_TMPDIR/docker.calls
  # shellcheck disable=SC2329,SC2317
  sleep() { :; }
  # shellcheck disable=SC2329,SC2317
  docker() {
    printf '%s\n' "$*" >>"$DOCKER_CALLS"
    (($(wc -l <"$DOCKER_CALLS") > 1)) && return 0
    echo 'Connection check failed: read tcp 127.0.0.1:41806->127.0.0.1:5432: i/o timeout.' >&2
    return 1
  }
  run pmm_register pgsql_pgss_pmm_17 pmm-admin add postgresql pgsql_pgss_pmm_17_service_1
  [[ $status -eq 0 ]]
  [[ $(grep -c '^exec pgsql_pgss_pmm_17 pmm-admin add postgresql' "$DOCKER_CALLS") -eq 2 ]]
}

@test "ensure_image pulls the published image before building one" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  docker() {
    printf '%s\n' "$*" >>"$DOCKER_CALLS"
    [[ $1 != image ]]
  }
  ensure_image ps 8.4
  grep -q '^pull --quiet ghcr.io/percona/pmm/qa/ps:8.4$' "$DOCKER_CALLS"
  grep -q '^tag ghcr.io/percona/pmm/qa/ps:8.4 pmm-qa/ps:8.4$' "$DOCKER_CALLS"
  [[ $(grep -c '^build ' "$DOCKER_CALLS") -eq 0 ]]

  : >"$DOCKER_CALLS"
  PREBAKED_REGISTRY='' ensure_image ps 8.4
  [[ $(grep -c '^pull ' "$DOCKER_CALLS") -eq 0 ]]
  grep -q '^build .* -t pmm-qa/ps:8.4 ' "$DOCKER_CALLS"
}

@test "ensure_image says why a pull failed, and PREBAKED_PULL=always pulls over a local copy" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  docker() {
    printf '%s\n' "$*" >>"$DOCKER_CALLS"
    case $1 in
      image) [[ ${LOCAL_COPY:-} == yes ]] ;;
      pull) echo 'Error response from daemon: Head "https://ghcr.io/v2/": unauthorized'; return 1 ;;
    esac
  }
  run ensure_image ps 8.4
  [[ $output == *'WARNING: Could not pull ghcr.io/percona/pmm/qa/ps:8.4: Error response from daemon: Head "https://ghcr.io/v2/": unauthorized'* ]]
  grep -q '^build .* -t pmm-qa/ps:8.4 ' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  LOCAL_COPY=yes ensure_image ps 8.4
  [[ $(grep -c '^pull ' "$DOCKER_CALLS") -eq 0 ]]

  LOCAL_COPY=yes PREBAKED_PULL=always run ensure_image ps 8.4
  [[ $status -eq 0 && $output == *'WARNING: Could not pull '* ]]
  grep -q '^pull --quiet ghcr.io/percona/pmm/qa/ps:8.4$' "$DOCKER_CALLS"
  [[ $(grep -c '^build ' "$DOCKER_CALLS") -eq 0 ]]
}

@test "the PS image builds on BASE_OS from the version's repository" {
  stub_prebaked_docker
  build_ps_image 8.0
  grep -q -- "^build --build-arg BASE_OS=oraclelinux:9 --build-arg PS_VERSION=8.0 --label org.opencontainers.image.source=https://github.com/percona/pmm -t pmm-qa/ps:8.0 $FRAMEWORK_DIR/images/ps$" "$DOCKER_CALLS"
  run build_ps_image 9.9
  [[ $status -ne 0 ]]
}

@test "every build passes every ARG its Dockerfile declares, for every published tag" {
  local engine tags tag call dockerfile arg
  stub_prebaked_docker
  for engine in ps mysql mariadb pxc-proxysql psmdb haproxy kerberos external valkey pdpgsql ssl-pdpgsql pgsql pcsm operations-node; do
    # Not `for tag in $(...)`: a failing image_tags there loops over nothing.
    tags=$(image_tags "$engine")
    for tag in $tags; do
      : >"$DOCKER_CALLS"
      "build_${engine//-/_}_image" "$tag"
      call=$(grep '^build ' "$DOCKER_CALLS")
      if [[ $call =~ \ -f\ ([^ ]+) ]]; then dockerfile=${BASH_REMATCH[1]}; else dockerfile=${call##* }/Dockerfile; fi
      while read -r arg; do
        [[ $call == *"--build-arg $arg="* ]] || { echo "$engine:$tag does not pass $arg"; return 1; }
      done < <(sed -n 's/^ARG \([A-Za-z_]*\).*/\1/p' "$dockerfile")
    done
  done
}

@test "build_images refuses latest for a versioned image" {
  run "$FRAMEWORK_DIR/build_images" ps=latest
  [[ $status -ne 0 && $output == *'PS latest has no prebaked image'* ]]
  run "$FRAMEWORK_DIR/build_images" psmdb=latest
  [[ $status -ne 0 && $output == *"PSMDB image tag 'latest' must end in -ol8 or -ol9"* ]]
}

@test "MySQL GR runs on the mysql image with mysql labels and no PS-only settings" {
  local database_runs
  stub_prebaked_docker
  parse_database_spec 'mysql=8.4,SETUP_TYPE=gr,QUERY_SOURCE=slowlog'
  dispatch_setup

  [[ $(grep -c '^run --detach --name mysql_pmm_gr_8_4_[123] ' "$DOCKER_CALLS") -eq 3 ]]
  grep -q -- '--label pmm-qa.engine=mysql .*--publish 3306:3306 --cgroupns=host .* pmm-qa/mysql:8.4$' "$DOCKER_CALLS"
  grep -q -- '--name mysql_pmm_gr_8_4_1 .*--volume /tmp/mysql-sockets/1:/var/lib/mysql-sockets ' "$DOCKER_CALLS"
  [[ $(grep -c '^socket=/var/lib/mysql-sockets/mysqld.sock$' "$BATS_TEST_TMPDIR/stdin/mysql_pmm_gr_8_4_1") -eq 2 ]]
  database_runs=$(grep '^run --detach --name mysql_pmm_gr_8_4_[123] ' "$DOCKER_CALLS")
  [[ $database_runs != *--privileged* ]]
  [[ $(grep -c 'nomad_agent_' "$DOCKER_CALLS") -eq 0 ]]
  [[ $(grep -c -- '--userstat' "$DOCKER_CALLS") -eq 0 ]]
  [[ $(grep -c 'log_slow_rate_limit' "$DOCKER_CALLS") -eq 0 ]]
  grep -Eq -- '--environment=mysql-gr-dev --cluster=mysql-gr-dev-cluster --replication-set=mysql-gr-replication --debug mysql_pmm_gr_8_4_2_[0-9]+ ' "$DOCKER_CALLS"
  grep -q -- '--time=60 run' "$DOCKER_CALLS"
}

@test "MySQL 5.7 publishes its port and builds from the 5.7 stage" {
  stub_prebaked_docker
  parse_database_spec 'mysql=5.7'
  dispatch_setup
  grep -q -- '--name mysql_pmm_5_7_1 .*--publish 3306:3306 pmm-qa/mysql:5.7 ' "$DOCKER_CALLS"
  grep -q -- '^run --rm --volume /tmp:/host-tmp busybox:1.37.0 ' "$DOCKER_CALLS"
  grep -q -- 'ln -s mysqld.sock /host-tmp/mysql-sockets/1/mysql.sock' "$DOCKER_CALLS"
  grep -q -- '--name mysql_pmm_5_7_1 --hostname mysql_pmm_5_7_1 --user root .*--volume /tmp/mysql-sockets/1:/var/run/mysqld ' "$DOCKER_CALLS"
  grep -q -- 'pmm-qa/mysql:5.7 .* --user=mysql' "$DOCKER_CALLS"
  grep -Eq -- '--environment=mysql-dev --cluster=mysql-single-dev-cluster --debug mysql_pmm_5_7_1_[0-9]+ ' "$DOCKER_CALLS"
  grep -q -- '^exec --detach --user root mysql_pmm_5_7_1 sh -c exec pmm-agent ' "$DOCKER_CALLS"

  build_mysql_image 5.7
  grep -q -- "^build --target mysql-57 --build-arg BASE_OS=oraclelinux:9 --build-arg MYSQL_VERSION=5.7 --build-arg SYSBENCH_VERSION=$SYSBENCH_VERSION --label org.opencontainers.image.source=https://github.com/percona/pmm -t pmm-qa/mysql:5.7 $FRAMEWORK_DIR/images/mysql$" "$DOCKER_CALLS"
  build_mysql_image 8.0
  grep -q -- "--target mysql-el9 --build-arg BASE_OS=oraclelinux:9 --build-arg MYSQL_VERSION=8.0 --build-arg SYSBENCH_VERSION=$SYSBENCH_VERSION --label org.opencontainers.image.source=https://github.com/percona/pmm -t pmm-qa/mysql:8.0 " "$DOCKER_CALLS"
}

@test "MariaDB runs its unit on the mariadb image with Performance Schema and its statements consumer on" {
  local database_run
  stub_prebaked_docker
  parse_database_spec 'mariadb=12.3'
  dispatch_setup

  database_run=$(grep '^run --detach --name mariadb_pmm_12_3_1 ' "$DOCKER_CALLS")
  [[ $database_run == *'--label pmm-qa.engine=mariadb '*'--publish 3306:3306 --cgroupns=host '*' pmm-qa/mariadb:12.3' ]]
  [[ $database_run != *mysql-sockets* ]]
  grep -qx 'performance_schema=ON' "$BATS_TEST_TMPDIR/stdin/mariadb_pmm_12_3_1"
  grep -qx 'performance_schema_consumer_events_statements_current=ON' "$BATS_TEST_TMPDIR/stdin/mariadb_pmm_12_3_1"
  grep -q -- '^exec mariadb_pmm_12_3_1 sh -ceu mariadb-install-db --user=mysql .*systemctl enable -q --now mariadb' "$DOCKER_CALLS"
  [[ $(grep -c -- '--userstat\|mysql-native-password\|log_slow_rate_limit\|super_read_only' "$DOCKER_CALLS") -eq 0 ]]
  grep -q 'SET GLOBAL read_only=OFF;' "$DOCKER_CALLS"
  grep -Eq -- 'pmm-admin add mysql --query-source=perfschema .*--environment=mariadb-dev --cluster=mariadb-single-dev-cluster --debug mariadb_pmm_12_3_1_[0-9]+ 127.0.0.1:3306' "$DOCKER_CALLS"
  grep -q -- '--time=60 run' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  build_mariadb_image 12.3
  grep -q -- "^build --build-arg BASE_OS=oraclelinux:9 --build-arg MARIADB_VERSION=12.3 --label org.opencontainers.image.source=https://github.com/percona/pmm -t pmm-qa/mariadb:12.3 $FRAMEWORK_DIR/images/mariadb$" "$DOCKER_CALLS"
}

@test "MariaDB rejects a topology or a version it cannot provision before touching docker" {
  local spec
  stub_prebaked_docker
  parse_database_spec 'mariadb=12.3'
  for spec in 'mariadb=12.3,SETUP_TYPE=replication' 'mariadb=12.3,NODES_COUNT=2' 'mariadb=10.1'; do
    run parse_database_spec "$spec"
    [[ $status -ne 0 ]] || { echo "accepted $spec"; return 1; }
  done
  [[ ! -s $DOCKER_CALLS ]]
}

@test "MariaDB rejects a SETUP_TYPE exported in the environment before touching docker" {
  stub_prebaked_docker
  parse_database_spec 'mariadb=12.3'
  SETUP_TYPE=replication run dispatch_setup
  [[ $status -ne 0 && $output == *"MARIADB runs a single node only (got SETUP_TYPE 'replication')"* ]]
  [[ ! -s $DOCKER_CALLS ]]
}

@test "MariaDB slow log turns on MariaDB's own replica statements variable" {
  local -A cluster=([engine]=mariadb [version]=12.3)
  mysql_sql() { printf '%s\n' "$2" >>"$BATS_TEST_TMPDIR/sql"; }
  mysql_enable_slowlog mariadb_pmm_12_3_1 cluster
  grep -q 'SET GLOBAL log_slow_slave_statements=ON;' "$BATS_TEST_TMPDIR/sql"
  [[ $(grep -c 'log_slow_replica_statements\|log_slow_rate_limit' "$BATS_TEST_TMPDIR/sql") -eq 0 ]]
}

@test "single PGSQL boots the prebaked node under systemd and registers it as pgsql_pgss_setup.yml did" {
  stub_prebaked_docker
  SHARD_NAME=nightly
  parse_database_spec 'pgsql=17'
  dispatch_setup

  grep -q -- '^run --detach --name pgsql_pgss_pmm_17 .*--cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock --publish 5448:5432 pmm-qa/pgsql:17$' "$DOCKER_CALLS"
  grep -q -- ' pgsql_pgss_pmm_17 container pgsql_pgss_pmm_17-nightly$' "$DOCKER_CALLS"
  grep -q "'StandardOutput=append:/pmm-agent.log'" "$DOCKER_CALLS"
  grep -Eq '^exec pgsql_pgss_pmm_17 pmm-admin add postgresql --username=pmm --password=pmm --query-source=pgstatements pgsql_pgss_pmm_17_service_[0-9]+$' "$DOCKER_CALLS"
  grep -q '^exec --detach pgsql_pgss_pmm_17 bash /run_queries.sh$' "$DOCKER_CALLS"
}

@test "PGSQL replication clones a replica on the prebaked image and names services as the playbook did" {
  stub_prebaked_docker
  parse_database_spec 'pgsql=16,SETUP_TYPE=replication,ENCRYPTED_CLIENT_CONFIG=true'
  dispatch_setup

  grep -q '^image inspect pmm-qa/pgsql:16$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name pgsql_pmm_16_1 .*--publish 6432:5432 pmm-qa/pgsql:16$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name pgsql_pmm_16_2 .*--publish 6433:5432 pmm-qa/pgsql:16$' "$DOCKER_CALLS"
  grep -q -- '^exec --user postgres --env PGPASSWORD=GRgrO9301RuF pgsql_pmm_16_2 timeout 120 pg_basebackup --pgdata=/var/lib/pgsql/16/data .*--host=pgsql_pmm_16_1 ' "$DOCKER_CALLS"
  [[ $(grep -c 'openssl genpkey' "$DOCKER_CALLS") -eq 2 ]]
  grep -q '^exec pgsql_pmm_16_2 pmm-admin add postgresql --username=pmm --password=pmm --query-source=pgstatements pgsql_pmm_16_2 --debug 127.0.0.1:5432$' "$DOCKER_CALLS"
  grep -q 'pgbench -i -s 1000 pgbench' "$DOCKER_CALLS"

  parse_database_spec 'pgsql=17,SETUP_TYPE=patroni'
  run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *'PGSQL SETUP_TYPE must be empty or replication'* ]]
}

@test "single PDPGSQL runs the prebaked node unprivileged, installs the client package and registers TCP and socket services" {
  stub_prebaked_docker
  parse_database_spec 'pdpgsql=17'
  GLOBAL_CLIENT_VERSION=3-dev-latest
  dispatch_setup

  grep -q -- '^run --detach --name pdpgsql_pmm_17_1 .*--cgroupns=host .*--publish 5432:5432 pmm-qa/pdpgsql:17$' "$DOCKER_CALLS"
  [[ $(grep -c -- '--privileged' "$DOCKER_CALLS") -eq 0 ]]
  grep -q -- '^run --detach --name pdpgsql_pmm_17_1 .*--cap-add NET_ADMIN ' "$DOCKER_CALLS"
  grep -Fq 'enable-only pmm3-client experimental && dnf install -y pmm-client' "$DOCKER_CALLS"
  grep -q "CREATE ROLE pmm LOGIN PASSWORD 'pmm' IN ROLE pg_monitor;" "$DOCKER_CALLS"
  grep -q -- ' pdpgsql_pmm_17_1 container pdpgsql_pmm_17_1$' "$DOCKER_CALLS"
  grep -Eq '^exec pdpgsql_pmm_17_1 pmm-admin add postgresql --query-source=pgstatmonitor --username=pmm --password=pmm pdpgsql_pmm_17_1_[0-9]+ --debug 127\.0\.0\.1:5432$' "$DOCKER_CALLS"
  grep -Eq '^exec pdpgsql_pmm_17_1 pmm-admin add postgresql .* --socket=/var/run/postgresql socket_pdpgsql_pmm_17_1_[0-9]+$' "$DOCKER_CALLS"
  grep -q "ALTER USER postgres WITH PASSWORD 'pass+this';" "$DOCKER_CALLS"
  grep -q '^exec --detach pdpgsql_pmm_17_1 bash /run_queries.sh$' "$DOCKER_CALLS"
}

@test "PDPGSQL patroni runs three nodes under etcd, builds PGSM_BRANCH and registers the Patroni API" {
  stub_prebaked_docker
  SHARD_NAME=nightly
  parse_database_spec 'pdpgsql=17,SETUP_TYPE=patroni,PGSM_BRANCH=feature,CLIENT_VERSION=3.9.1'
  dispatch_setup

  grep -q -- '--name pdpgsql_pmm_patroni_17_3 .*--publish 6434:5432 ' "$DOCKER_CALLS"
  [[ $(grep -c "git clone --branch 'feature'" "$DOCKER_CALLS") -eq 3 ]]
  [[ $(grep -c 'percona-postgresql17-devel$' "$DOCKER_CALLS") -eq 3 ]]
  grep -Fq 'enable-only pmm3-client release && dnf install -y pmm-client-3.9.1' "$DOCKER_CALLS"
  grep -q 'bin_dir: /usr/pgsql-17/bin' "$BATS_TEST_TMPDIR/stdin/pdpgsql_pmm_patroni_17_2"
  [[ $(grep -c '^exec --detach --user postgres pdpgsql_pmm_patroni_17_[123] sh -c exec patroni /patroni.yml' "$DOCKER_CALLS") -eq 3 ]]
  grep -q 'stanza=patroni_backup .*stanza-create' "$DOCKER_CALLS"
  grep -q '^exec --user root pdpgsql_pmm_patroni_17_1 systemctl stop postgresql$' "$DOCKER_CALLS"
  grep -q '^exec --user root pdpgsql_pmm_patroni_17_2 systemctl stop postgresql$' "$DOCKER_CALLS"
  grep -q '^exec --user root pdpgsql_pmm_patroni_17_3 systemctl stop postgresql$' "$DOCKER_CALLS"
  grep -q -- ' pdpgsql_pmm_patroni_17_2 container pdpgsql_pmm_patroni_17_2-nightly$' "$DOCKER_CALLS"
  grep -Eq -- '^exec pdpgsql_pmm_patroni_17_2 pmm-admin add postgresql --query-source=pgstatmonitor --username=postgres --password=pass\+this --cluster=pdpgsql_patroni_cluster --environment=pdpgsql_patroni_environment pdpgsql_pmm_patroni_17_2_[0-9]+ ' "$DOCKER_CALLS"
  grep -Eq -- '^exec pdpgsql_pmm_patroni_17_1 pmm-admin add external --listen-port=8008 --service-name=patroni_service_1_[0-9]+$' "$DOCKER_CALLS"
  grep -Eq -- '^exec pdpgsql_pmm_patroni_17_3 pmm-admin add external --listen-port=8008 --cluster=pdpgsql_patroni_service_cluster --environment=pdpgsql_patroni_service_environment --service-name=patroni_service_3_[0-9]+$' "$DOCKER_CALLS"
}

@test "PDPGSQL replication streams a basebackup replica and rejects an unknown SETUP_TYPE" {
  stub_prebaked_docker
  parse_database_spec 'pdpgsql=16,SETUP_TYPE=replication,CLIENT_VERSION=https://example.com/pmm-client.tar.gz'
  fetch_client_tarball() { printf '/cache/client.tar.gz'; }
  dispatch_setup

  grep -q -- '^exec --user postgres --env PGPASSWORD=GRgrO9301RuF pdpgsql_pmm_replication_16_2 timeout 120 pg_basebackup .*--host=pdpgsql_pmm_replication_16_1 ' "$DOCKER_CALLS"
  [[ $(grep -c 'pg_basebackup' "$DOCKER_CALLS") -eq 1 ]]
  grep -q '^exec --user root pdpgsql_pmm_replication_16_2 systemctl stop postgresql$' "$DOCKER_CALLS"
  grep -Eq -- '--cluster=pdpgsql_replication_cluster --environment=pdpgsql_replication_environment pdpgsql_pmm_replication_16_2_[0-9]+ ' "$DOCKER_CALLS"
  grep -q "pg_create_logical_replication_slot('test_slot', 'test_decoding')" "$DOCKER_CALLS"

  parse_database_spec 'pdpgsql=17,SETUP_TYPE=gr'
  run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *'PDPGSQL SETUP_TYPE must be empty, replication or patroni'* ]]
}

@test "PSMDB pss runs the compose stack on the prebaked image and registers every member" {
  stub_prebaked_docker
  parse_database_spec 'psmdb=7.0,SETUP_TYPE=pss,GSSAPI=true,OL_VERSION=8'
  GLOBAL_CLIENT_VERSION=3-dev-latest
  dispatch_setup

  grep -q '^tag pmm-qa/psmdb:7.0-ol8 replica_member/local$' "$DOCKER_CALLS"
  grep -q '^tag pmm-qa/kerberos:latest kerberos/local$' "$DOCKER_CALLS"
  grep -q '^compose -f docker-compose-rs.yaml up -d --no-deps minio createbucket$' "$DOCKER_CALLS"
  ! grep -q 'compose.* build' "$DOCKER_CALLS" || false
  grep -Fq 'exec -i rs101 mongo --quiet --eval rs.initiate({ _id: "rs", members: [{ _id: 0, host: "rs101:27017", priority: 2 },{ _id: 1, host: "rs102:27017", priority: 1 },{ _id: 2, host: "rs103:27017", priority: 1 }] })' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # a literal $external
  grep -Fq 'getSiblingDB("$external").createUser({ user: "pmm@PERCONATEST.COM"' "$DOCKER_CALLS"
  [[ $(grep -c '^exec rs10[123] systemctl restart pbm-agent$' "$DOCKER_CALLS") -eq 3 ]]
  [[ $(grep -c '>/etc/systemd/system/pmm-agent.service.d/pmm-qa.conf' "$DOCKER_CALLS") -eq 3 ]]
  [[ $(grep -c '"\[Service\]" "User=root" "Group=root" ' "$DOCKER_CALLS") -eq 3 ]]
  grep -q '^exec rs101 pbm config --file /etc/pbm/minio.yaml$' "$DOCKER_CALLS"
  [[ $(grep -c 'tr -d - </proc/sys/kernel/random/uuid >/etc/machine-id' "$DOCKER_CALLS") -eq 3 ]]
  grep -Eq '^exec -e PMM_AGENT_SETUP_NODE_ADDRESS=rs102 -e PMM_AGENT_SETUP_NODE_NAME=rs102\._[0-9]+ rs102 pmm-agent setup --config-file=/usr/local/percona/pmm/config/pmm-agent.yaml$' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # a literal $external
  grep -Eq '^exec rs101 pmm-admin add mongodb --enable-all-collectors --agent-password=mypass rs101_gssapi_[0-9]+ --environment=psmdb-dev --cluster=replicaset --replication-set=rs --username=pmm@PERCONATEST.COM --password=password1 --authentication-mechanism=GSSAPI --authentication-database=\$external --host=rs101 --port=27017$' "$DOCKER_CALLS"
  grep -q '^exec rs101 mgodatagen -f /etc/datagen/replicaset.json' "$DOCKER_CALLS"
  ! grep -q -e '--name mongot' -e 'add external' -e 'mongotUser' "$DOCKER_CALLS" || false
}

@test "PSMDB psa with the extra set registers the arbiters and the extra set as the scripts did" {
  stub_prebaked_docker
  parse_database_spec 'psmdb,SETUP_TYPE=psa,COMPOSE_PROFILES=extra,MINIO=false'
  dispatch_setup

  grep -q '^tag pmm-qa/psmdb:8.3-ol9 replica_member/local$' "$DOCKER_CALLS"
  ! grep -q 'minio createbucket' "$DOCKER_CALLS" || false
  grep -Fq '{ _id: 2, host: "rs103:27017", arbiterOnly: true }' "$DOCKER_CALLS"
  grep -Fq '{ _id: 2, host: "rs203:27017", arbiterOnly: true }' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # a literal $external
  ! grep -Fq '$external' "$DOCKER_CALLS" || false
  grep -q '^exec rs103 systemctl stop pbm-agent$' "$DOCKER_CALLS"
  grep -q '^exec rs203 systemctl stop pbm-agent$' "$DOCKER_CALLS"
  grep -Eq '^exec rs103 pmm-admin add mongodb --enable-all-collectors --agent-password=mypass rs103_[0-9]+ --environment=psmdb-dev --cluster=replicaset --replication-set=rs --host=rs103 --port=27017$' "$DOCKER_CALLS"
  grep -Eq '^exec rs202 pmm-admin add mongodb --enable-all-collectors --agent-password=mypass rs202_[0-9]+ --cluster=replicaset --username=pmm --password=pmmpass --host=rs202 --port=27017$' "$DOCKER_CALLS"
  grep -Eq '^exec rs203 pmm-admin add mongodb --enable-all-collectors --agent-password=mypass rs203_[0-9]+ --cluster=replicaset --replication-set=rs1 --host=rs203 --port=27017$' "$DOCKER_CALLS"
}

@test "PSMDB psa adds the arbiter through 127.0.0.1 with a released client older than 3.11.0" {
  stub_prebaked_docker
  parse_database_spec 'psmdb=8.3,SETUP_TYPE=psa,MINIO=false'
  PMM_ADMIN_VERSION=3.10.0
  dispatch_setup

  grep -Eq '^exec rs103 pmm-admin add mongodb --enable-all-collectors --agent-password=mypass rs103_[0-9]+ --environment=psmdb-dev --cluster=replicaset --replication-set=rs --host=127.0.0.1 --port=27017$' "$DOCKER_CALLS"
  grep -Eq '^exec rs102 pmm-admin add mongodb .* --host=rs102 --port=27017$' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  PMM_ADMIN_VERSION=3.10.1-v3-4443b2b90
  dispatch_setup
  grep -Eq '^exec rs103 pmm-admin add mongodb .* --host=rs103 --port=27017$' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  PMM_ADMIN_VERSION=fail
  run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *'Could not read the pmm-admin version on rs103.'* ]]
  ! grep -q '^exec rs103 pmm-admin add mongodb' "$DOCKER_CALLS" || false
}

@test "PSMDB MONGOT runs a mongot beside each data-bearing member and registers it as an external service" {
  stub_prebaked_docker
  eval "$(declare -f docker | sed '1s/^docker/prebaked_docker/')"
  # shellcheck disable=SC2329,SC2317
  docker() {
    if [[ $1 == compose ]]; then
      printf 'config-dir %s\n' "${MONGOD_RS_CONFIG_DIR-}" >>"$DOCKER_CALLS"
    fi
    prebaked_docker "$@"
  }
  parse_database_spec 'psmdb=8.3,SETUP_TYPE=psa,MONGOT=true,MINIO=false'
  dispatch_setup

  grep -q '^config-dir ./conf/mongod-rs-mongot$' "$DOCKER_CALLS"
  [[ $(grep -n '^rm -fv mongot1 mongot2 mongot3$' "$DOCKER_CALLS" | cut -d: -f1) -lt \
    $(grep -n '^compose -f docker-compose-rs.yaml down' "$DOCKER_CALLS" | cut -d: -f1) ]]
  grep -Fq 'createUser({ user: "mongotUser", pwd: "mongotpass", roles: [{ role: "searchCoordinator", db: "admin" }] })' "$DOCKER_CALLS"
  grep -q '^pull percona/percona-search-mongodb:1.70.5-3$' "$DOCKER_CALLS"
  for i in 1 2; do
    grep -q "^run --detach --name mongot$i --label pmm-qa.engine=psmdb --network container:rs10$i --volume $QA_INTEGRATION_ROOT/pmm_psmdb-pbm_setup/conf/mongot/mongot.yml:/etc/mongot/mongot.yml:ro --env MONGOT_PASSWORD=mongotpass --entrypoint sh percona/percona-search-mongodb:1.70.5-3 -c " "$DOCKER_CALLS"
    grep -q "^exec rs10$i curl -fsS http://127.0.0.1:8080/health$" "$DOCKER_CALLS"
    grep -Eq "^exec rs10$i pmm-admin add external --listen-port=9946 --service-name=mongot${i}_[0-9]+ --environment=psmdb-dev --cluster=replicaset --replication-set=rs$" "$DOCKER_CALLS"
  done
  ! grep -q -- '--name mongot3' "$DOCKER_CALLS" || false
  ! grep -q '^exec rs103 pmm-admin add external' "$DOCKER_CALLS" || false
  grep -Fq 'createSearchIndexes: "movies"' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # literal $search and $vectorSearch
  grep -Fq '$search: { index: "default", text: { query: "space", path: "plot" } }' "$DOCKER_CALLS"
  # shellcheck disable=SC2016
  grep -Fq '$vectorSearch' "$DOCKER_CALLS"
}

@test "PSMDB MONGOT is refused below 8.3, on a sharded cluster and with inMemory" {
  local spec
  stub_prebaked_docker
  for spec in 'psmdb=8.0,MONGOT=true' 'psmdb=8.3,SETUP_TYPE=shards,MONGOT=true' 'psmdb=8.3,MONGOT=true,STORAGE_ENGINE=inMemory'; do
    parse_database_spec "$spec"
    run dispatch_setup
    [[ $status -ne 0 && $output == *'MONGOT needs PSMDB 8.3 or newer and a pss or psa replica set on wiredTiger'* ]]
  done
  [[ ! -s $DOCKER_CALLS ]]
}

@test "PSMDB sharding initiates three sets, adds both shards and registers mongos" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  psmdb_traffic() { printf 'traffic\n' >>"$DOCKER_CALLS"; }
  record_compose_config_dirs
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=shards'
  dispatch_setup

  grep -q '^compose -f docker-compose-sharded.yaml up -d$' "$DOCKER_CALLS"
  ! grep -q kerberos/local "$DOCKER_CALLS" || false
  for name in rs1 rs2 rscfg; do
    grep -Fq "rs.initiate({ _id: \"$name\", members: [{ _id: 0, host: \"${name}01:27017\", priority: 2 }" "$DOCKER_CALLS"
  done
  grep -Fq 'sh.addShard("rs2/rs201:27017,rs202:27017,rs203:27017")' "$DOCKER_CALLS"
  grep -Eq '^exec rscfg02 pmm-admin add mongodb --enable-all-collectors --agent-password=mypass rscfg02_[0-9]+ --environment=mongo-sharded-dev --cluster=sharded --replication-set=rscfg --username=pmm --password=pmmpass --host=rscfg02 --port=27017$' "$DOCKER_CALLS"
  grep -Eq '^exec -e PMM_AGENT_SETUP_NODE_ADDRESS=mongos -e PMM_AGENT_SETUP_NODE_NAME=mongos_[0-9]+ mongos pmm-agent setup ' "$DOCKER_CALLS"
  grep -Eq '^exec mongos pmm-admin add mongodb --enable-all-collectors --agent-password=mypass mongos_[0-9]+ --disable-collectors=indexstats --environment=mongo-sharded-dev --cluster=sharded --username=pmm --password=pmmpass 127\.0\.0\.1:27017$' "$DOCKER_CALLS"
  [[ $(grep -c 'systemctl restart pbm-agent$' "$DOCKER_CALLS") -eq 9 ]]
  [[ $(grep -c 'pbm config' "$DOCKER_CALLS") -eq 1 ]]
  grep -q '^exec rscfg01 pbm config --file /etc/pbm/minio.yaml$' "$DOCKER_CALLS"
  [[ $(grep -c 'keep_chunks_moving' "$DOCKER_CALLS") -eq 0 ]]
  grep -q '^traffic$' "$DOCKER_CALLS"
  grep -q '^config rs= rs1= rs2= cfg= mongos=$' "$DOCKER_CALLS"
  ! grep -q -- '--query-source' "$DOCKER_CALLS" || false
  grep -Fq 'diagnosticDataCollectionDirectoryPath: "/var/lib/mongo/mongos.diagnostic.data"' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=shards,MINIO=false'
  dispatch_setup
  [[ $(grep -c 'systemctl restart pbm-agent$' "$DOCKER_CALLS") -eq 9 ]]
  ! grep -q 'pbm config' "$DOCKER_CALLS" || false

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=shards,EXTERNAL_PBM=true'
  dispatch_setup
  [[ $(grep -c '^exec [a-z0-9]* systemctl mask --now pbm-agent$' "$DOCKER_CALLS") -eq 9 ]]
  [[ $(grep -c '^exec pbm-external systemctl enable --now pbm-agent@' "$DOCKER_CALLS") -eq 9 ]]
  grep -q '^exec pbm-external systemctl enable --now pbm-agent@rscfg03$' "$DOCKER_CALLS"
  grep -Fq 'exec -e PBM_MONGODB_URI=mongodb://pbm:pbmpass@rscfg01:27017,rscfg02:27017,rscfg03:27017/?replicaSet=rscfg pbm-external pbm config --file /etc/pbm/minio.yaml' "$DOCKER_CALLS"
  ! grep -q 'restart pbm-agent' "$DOCKER_CALLS" || false
}

# The stub logs arguments only, and compose reads the config directories it mounts from the environment.
record_compose_config_dirs() {
  eval "stubbed_$(declare -f docker)"
  # shellcheck disable=SC2329,SC2317
  docker() {
    if [[ $1 == compose && $* == *' up -d' ]]; then
      printf 'config rs=%s rs1=%s rs2=%s cfg=%s mongos=%s\n' "${MONGOD_RS_CONFIG_DIR:-}" "${MONGOD_RS1_CONFIG_DIR:-}" \
        "${MONGOD_RS2_CONFIG_DIR:-}" "${MONGOD_CFG_CONFIG_DIR:-}" "${MONGOS_CONFIG_DIR:-}" >>"$DOCKER_CALLS"
    fi
    stubbed_docker "$@"
  }
}

# Usage: assert_file_log FILE LOG_PATH
assert_file_log() {
  grep -q '^  destination: file$' "$1"
  grep -q "^  path: $2$" "$1"
  grep -q '^  logAppend: true$' "$1"
  ! grep -q syslog "$1" || false
}

# Usage: recorded_config_dir rs|rs1|rs2|cfg|mongos
recorded_config_dir() {
  local line re=" $1=([^ ]*)"
  line=$(grep '^config ' "$DOCKER_CALLS" | tail -n 1)
  [[ $line =~ $re ]]
  printf '%s\n' "${BASH_REMATCH[1]}"
}

@test "PSMDB SLOW_OP_MS profiles only slower operations on the replica set and is refused elsewhere" {
  stub_prebaked_docker
  record_compose_config_dirs
  TMPDIR=$BATS_TEST_TMPDIR
  parse_database_spec 'psmdb,SETUP_TYPE=pss,SLOW_OP_MS=100,MINIO=false'
  dispatch_setup

  local dir
  dir=$(recorded_config_dir rs)
  [[ $dir == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-slowop.mongod-rs.* ]]
  grep -q '^  mode: slowOp$' "$dir/mongod.conf"
  grep -q '^  slowOpThresholdMs: 100$' "$dir/mongod.conf"
  grep -q '^  replSetName: "rs"$' "$dir/mongod.conf"
  grep -q '^  mode: all$' "$QA_INTEGRATION_ROOT/pmm_psmdb-pbm_setup/conf/mongod-rs/mongod.conf"

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb,SETUP_TYPE=pss,QUERY_SOURCE=mongolog,SLOW_OP_MS=250,MINIO=false'
  dispatch_setup
  dir=$(recorded_config_dir rs)
  grep -q '^  slowOpThresholdMs: 250$' "$dir/mongod.conf"
  assert_file_log "$dir/mongod.conf" /var/log/mongo/mongod.log

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb,SETUP_TYPE=sharding,SLOW_OP_MS=100'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PSMDB SLOW_OP_MS needs SETUP_TYPE pss or psa, got 'sharding'."* ]]

  parse_database_spec 'psmdb,SETUP_TYPE=pss,SLOW_OP_MS=fast'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PSMDB SLOW_OP_MS must be a whole number of milliseconds, got 'fast'."* ]]
  [[ ! -s $DOCKER_CALLS ]]
}

@test "PSMDB QUERY_SOURCE=mongolog gives the replica set a file log and registers its members with mongolog" {
  stub_prebaked_docker
  record_compose_config_dirs
  TMPDIR=$BATS_TEST_TMPDIR
  parse_database_spec 'psmdb,SETUP_TYPE=pss,QUERY_SOURCE=mongolog,MINIO=false'
  dispatch_setup

  local dir
  dir=$(recorded_config_dir rs)
  [[ $dir == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-rs.* ]]
  grep -q '^config rs=[^ ]* rs1= rs2= cfg= mongos=$' "$DOCKER_CALLS"
  assert_file_log "$dir/mongod.conf" /var/log/mongo/mongod.log
  grep -q '^  replSetName: "rs"$' "$dir/mongod.conf"
  for node in rs101 rs102 rs103; do
    grep -Eq "^exec $node pmm-admin add mongodb --enable-all-collectors --query-source=mongolog --agent-password=mypass ${node}_[0-9]+ " "$DOCKER_CALLS"
  done

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb,SETUP_TYPE=pss,QUERY_SOURCE=mongolog,STORAGE_ENGINE=inmemory,MINIO=false'
  dispatch_setup
  dir=$(recorded_config_dir rs)
  [[ $dir == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-rs-inmemory.* ]]
  assert_file_log "$dir/mongod.conf" /var/log/mongo/mongod.log

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.3,SETUP_TYPE=pss,QUERY_SOURCE=mongolog,MONGOT=true,MINIO=false'
  dispatch_setup
  dir=$(recorded_config_dir rs)
  [[ $dir == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-rs-mongot.* ]]
  assert_file_log "$dir/mongod.conf" /var/log/mongo/mongod.log
}

@test "PSMDB sharding with QUERY_SOURCE=mongolog gives every mongod and mongos a file log" {
  stub_prebaked_docker
  record_compose_config_dirs
  # shellcheck disable=SC2329,SC2317
  psmdb_traffic() { :; }
  TMPDIR=$BATS_TEST_TMPDIR
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=sharding,QUERY_SOURCE=mongolog'
  dispatch_setup

  local rs1 rs2 cfg mongos dir
  rs1=$(recorded_config_dir rs1) rs2=$(recorded_config_dir rs2) cfg=$(recorded_config_dir cfg) mongos=$(recorded_config_dir mongos)
  grep -q '^config rs= ' "$DOCKER_CALLS"
  [[ $rs1 == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-rs1.* ]]
  [[ $rs2 == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-rs2.* ]]
  [[ $cfg == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-cfg.* ]]
  [[ $mongos == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongos.* ]]
  for dir in "$rs1" "$rs2" "$cfg"; do
    assert_file_log "$dir/mongod.conf" /var/log/mongo/mongod.log
  done
  grep -q '^  clusterRole: configsvr$' "$cfg/mongod.conf"
  assert_file_log "$mongos/mongos.conf" /var/log/mongo/mongos.log
  [[ -f $mongos/mongos.service ]]
  [[ $(grep -Ec '^exec (rs[12]0[123]|rscfg0[123]|mongos) pmm-admin add mongodb --enable-all-collectors --query-source=mongolog --agent-password=mypass ' "$DOCKER_CALLS") -eq 10 ]]
  ! grep -q diagnosticDataCollection "$DOCKER_CALLS" || false
}

@test "PSMDB standalone_no_pbm runs one mongod with no replica set or PBM and registers it" {
  stub_prebaked_docker
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=standalone_no_pbm'
  GLOBAL_CLIENT_VERSION=3-dev-latest
  dispatch_setup

  grep -Eq -- "^run --detach --name psmdb-standalone --hostname psmdb-standalone --label pmm-qa.engine=psmdb --network pmm-qa -e PMM_AGENT_SERVER_ADDRESS=pmm-server:8443 -e PMM_AGENT_SERVER_USERNAME=admin -e PMM_AGENT_SERVER_PASSWORD -e PMM_AGENT_SERVER_INSECURE_TLS=1 --volume [^ ]*/conf/mongod-standalone:/etc/mongod --volume [^ ]*/conf/datagen:/etc/datagen:ro --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock pmm-qa/psmdb:8.0-ol9\$" "$DOCKER_CALLS"
  ! grep -q -- '--privileged' "$DOCKER_CALLS" || false
  ! grep -q '^tag ' "$DOCKER_CALLS" || false
  ! grep -q '^compose ' "$DOCKER_CALLS" || false
  grep -q '^exec psmdb-standalone systemctl mask --now pbm-agent$' "$DOCKER_CALLS"
  ! grep -Eq 'pbm config|restart pbm-agent|sysconfig/pbm-agent' "$DOCKER_CALLS" || false
  ! grep -q 'rs.initiate' "$DOCKER_CALLS" || false
  grep -Fq 'admin.createUser({ user: "root", pwd: "root"' "$DOCKER_CALLS"
  grep -Fq 'admin.createUser({ user: "pmm", pwd: "pmmpass"' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # a literal $external
  ! grep -Fq '$external' "$DOCKER_CALLS" || false
  grep -Eq '^exec -e PMM_AGENT_SETUP_NODE_ADDRESS=psmdb-standalone -e PMM_AGENT_SETUP_NODE_NAME=psmdb-standalone\._[0-9]+ psmdb-standalone pmm-agent setup --config-file=/usr/local/percona/pmm/config/pmm-agent.yaml$' "$DOCKER_CALLS"
  grep -Eq '^exec psmdb-standalone pmm-admin add mongodb --enable-all-collectors --agent-password=mypass psmdb-standalone_[0-9]+ --environment=psmdb-dev --cluster=standalone --username=pmm --password=pmmpass --host=psmdb-standalone --port=27017$' "$DOCKER_CALLS"
  grep -q '^exec psmdb-standalone mgodatagen -f /etc/datagen/replicaset.json --uri=mongodb://pmm:pmmpass@127.0.0.1:27017$' "$DOCKER_CALLS"
}

@test "PSMDB standalone_no_pbm gives mongod a file log for mongolog and rejects what it cannot honour" {
  stub_prebaked_docker
  TMPDIR=$BATS_TEST_TMPDIR
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=standalone_no_pbm,QUERY_SOURCE=mongolog'
  dispatch_setup

  local dir
  dir=$(sed -n 's/^run .* --volume \([^ ]*\):\/etc\/mongod .*/\1/p' "$DOCKER_CALLS")
  [[ $dir == "$BATS_TEST_TMPDIR"/pmm-framework-psmdb-mongolog.mongod-standalone.* ]]
  assert_file_log "$dir/mongod.conf" /var/log/mongo/mongod.log
  ! grep -q '^  replSetName' "$dir/mongod.conf" || false
  grep -Eq '^exec psmdb-standalone pmm-admin add mongodb --enable-all-collectors --query-source=mongolog ' "$DOCKER_CALLS"

  local spec
  for spec in 'GSSAPI=true' 'COMPOSE_PROFILES=extra' 'STORAGE_ENGINE=inmemory'; do
    : >"$DOCKER_CALLS"
    parse_database_spec "psmdb=8.0,SETUP_TYPE=standalone_no_pbm,$spec"
    run dispatch_setup
    [[ $status -ne 0 ]]
    [[ $output == *'PSMDB SETUP_TYPE=standalone_no_pbm does not support GSSAPI, the extra compose profile or the inMemory STORAGE_ENGINE.'* ]]
    ! grep -q '^run ' "$DOCKER_CALLS" || false
  done

  for spec in standalone pbm_standalone; do
    parse_database_spec "psmdb=8.0,SETUP_TYPE=$spec"
    run dispatch_setup
    [[ $status -ne 0 ]]
    [[ $output == *"Unsupported PSMDB SETUP_TYPE '$spec'."* ]]
  done
}

@test "PSMDB EXTERNAL_PBM runs PBM from packages in an empty container, and the default does not" {
  stub_prebaked_docker
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=pss'
  dispatch_setup
  ! grep -Eq 'pbm-external|cron.d' "$DOCKER_CALLS" || false
  grep -q '^exec rs101 pbm config --file /etc/pbm/minio.yaml$' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=pss,EXTERNAL_PBM=true'
  dispatch_setup
  local uri='mongodb://pbm:pbmpass@rs101:27017,rs102:27017,rs103:27017/?replicaSet=rs'
  grep -Eq -- "^run --detach --name pbm-external --hostname pbm-external --label pmm-qa.engine=psmdb --network pmm-qa --volume [^ ]*/conf/pbm:/etc/pbm:ro --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock oraclelinux:9 /usr/sbin/init\$" "$DOCKER_CALLS"
  grep -Fq 'exec --user root pbm-external sh -ceu' "$DOCKER_CALLS"
  grep -Fq 'percona-release enable pbm release' "$DOCKER_CALLS"
  grep -Fq 'dnf install -y percona-backup-mongodb-2.9.1-1.el9 cronie' "$DOCKER_CALLS"
  grep -Fq "sed 's#/etc/sysconfig/pbm-agent#&-%i#' /usr/lib/systemd/system/pbm-agent.service >/etc/systemd/system/pbm-agent@.service" "$DOCKER_CALLS"
  [[ $(grep -c '^exec rs10[123] systemctl mask --now pbm-agent$' "$DOCKER_CALLS") -eq 3 ]]
  ! grep -Eq 'restart pbm-agent|^exec rs101 pbm config' "$DOCKER_CALLS" || false
  local node
  for node in rs101 rs102 rs103; do
    grep -Fq "exec pbm-external sh -c echo 'PBM_MONGODB_URI=mongodb://pbm:pbmpass@$node:27017' >/etc/sysconfig/pbm-agent-$node" "$DOCKER_CALLS"
    grep -q "^exec pbm-external systemctl enable --now pbm-agent@$node\$" "$DOCKER_CALLS"
  done
  grep -Fq "exec -e PBM_MONGODB_URI=$uri pbm-external pbm config --file /etc/pbm/minio.yaml" "$DOCKER_CALLS"
  grep -Fq "exec -e PBM_MONGODB_URI=$uri pbm-external pbm config --set pitr.enabled=true --set pitr.oplogSpanMin=1" "$DOCKER_CALLS"
  grep -Fq "'PBM_MONGODB_URI=$uri' '*/15 * * * * root /usr/bin/pbm backup --type=logical >>/var/log/pbm-external-backup.log 2>&1' >/etc/cron.d/pbm-external-backup" "$DOCKER_CALLS"
  grep -q '^exec pbm-external systemctl enable --now crond$' "$DOCKER_CALLS"
  grep -Fq "exec -e PBM_MONGODB_URI=$uri pbm-external sh -c [ \"\$(pbm status | grep -c 'pbm-agent.*OK')\" -eq 3 ]" "$DOCKER_CALLS"
  grep -Fq "exec -e PBM_MONGODB_URI=$uri pbm-external pbm backup --type=logical --wait" "$DOCKER_CALLS"
  [[ $(grep -n 'pbm status' "$DOCKER_CALLS" | cut -d: -f1) -lt $(grep -n 'pbm backup --type=logical --wait' "$DOCKER_CALLS" | cut -d: -f1) ]]
  [[ $(grep -n 'pbm config --file' "$DOCKER_CALLS" | cut -d: -f1) -gt $(grep -n 'systemctl enable --now pbm-agent@rs103' "$DOCKER_CALLS" | cut -d: -f1) ]]

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=psa,EXTERNAL_PBM=true'
  dispatch_setup
  [[ $(grep -c '^exec rs10[123] systemctl mask --now pbm-agent$' "$DOCKER_CALLS") -eq 3 ]]
  [[ $(grep -c '^exec pbm-external systemctl enable --now pbm-agent@' "$DOCKER_CALLS") -eq 2 ]]
  ! grep -q 'pbm-agent@rs103' "$DOCKER_CALLS" || false
  grep -Fq 'PBM_MONGODB_URI=mongodb://pbm:pbmpass@rs101:27017,rs102:27017/?replicaSet=rs pbm-external pbm backup' "$DOCKER_CALLS"
}

@test "the external PBM PITR setting retries while the storage resync runs and stops on any other error" {
  local calls=$BATS_TEST_TMPDIR/pitr.calls message
  # shellcheck disable=SC2329,SC2317
  docker() {
    [[ $* == *'pbm config --set pitr.enabled=true'* ]] || return 0
    printf 'x\n' >>"$calls"
    if (( $(wc -l <"$calls") == 1 )); then
      printf '%s\n' "$message" >&2
      return 1
    fi
  }

  : >"$calls"
  message='Error: another operation in progress, Resync storage/6b0daed468b33e5ff2306319 [rs/rs102:27017]'
  run psmdb_external_pbm 'mongodb://pbm:pbmpass@rs101:27017/?replicaSet=rs' rs101
  [[ $status -eq 0 ]]
  [[ $(wc -l <"$calls") -eq 2 ]]

  : >"$calls"
  message='Error: connect to mongodb: server selection error'
  run psmdb_external_pbm 'mongodb://pbm:pbmpass@rs101:27017/?replicaSet=rs' rs101
  [[ $status -ne 0 ]]
  [[ $(wc -l <"$calls") -eq 1 ]]
}

@test "the external PBM install retries a dnf metadata lock error and stops on any other" {
  local calls=$BATS_TEST_TMPDIR/install.calls message
  # shellcheck disable=SC2329,SC2317
  docker() {
    printf 'x\n' >>"$calls"
    if (( $(wc -l <"$calls") == 1 )); then
      printf '%s\n' "$message" >&2
      return 1
    fi
  }

  : >"$calls"
  message="[Errno 2] No such file or directory: '/var/cache/dnf/metadata_lock.pid'"
  run psmdb_pbm_install pbm-external
  [[ $status -eq 0 ]]
  [[ $(wc -l <"$calls") -eq 2 ]]

  : >"$calls"
  message='Error: Unable to find a match: percona-backup-mongodb'
  run psmdb_pbm_install pbm-external
  [[ $status -ne 0 ]]
  [[ $(wc -l <"$calls") -eq 1 ]]
}

@test "PSMDB EXTERNAL_PBM needs the storage, a PBM setup and no extra set, and says so before it starts anything" {
  stub_prebaked_docker
  local spec message
  while IFS='|' read -r spec message; do
    : >"$DOCKER_CALLS"
    parse_database_spec "$spec"
    run dispatch_setup
    [[ $status -ne 0 ]]
    [[ $output == *"$message"* ]]
    ! grep -Eq '^(run|compose|tag) ' "$DOCKER_CALLS" || false
  done <<'SPECS'
psmdb=8.0,SETUP_TYPE=pss,EXTERNAL_PBM=true,MINIO=false|PSMDB EXTERNAL_PBM=true needs MINIO=true: the backups go to its storage.
psmdb=8.0,SETUP_TYPE=standalone_no_pbm,EXTERNAL_PBM=true|PSMDB EXTERNAL_PBM=true needs PBM, which SETUP_TYPE=standalone_no_pbm does not run.
psmdb=8.0,SETUP_TYPE=pss,EXTERNAL_PBM=true,COMPOSE_PROFILES=extra|PSMDB EXTERNAL_PBM=true does not support the extra compose profile.
SPECS
}

@test "PSMDB OPERATIONS prepares every node for Operations for MongoDB scans, and the default does not" {
  stub_prebaked_docker
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=pss,MINIO=false'
  dispatch_setup
  ! grep -Eq 'python3|mongodb_uri|iproute|PMM_AGENT_SETUP_FORCE' "$DOCKER_CALLS" || false
  grep -Eq '^exec -e PMM_AGENT_SETUP_NODE_ADDRESS=rs101 -e PMM_AGENT_SETUP_NODE_NAME=rs101\._[0-9]+ rs101 pmm-agent setup ' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=psa,COMPOSE_PROFILES=extra,MINIO=false,OPERATIONS=true'
  dispatch_setup
  ! grep -q 'dnf install' "$DOCKER_CALLS" || false
  [[ $(grep -c '^exec --user root rs[12]0[123] sh -c command -v ip && python3 -m venv --copies /tmp/pmm-qa-venv-check' "$DOCKER_CALLS") -eq 6 ]]
  grep -Fq 'exec --user root rs102 sh -ceu umask 077; echo mongodb://pmm:pmmpass@rs102:27017 >/root/.mongodb_uri' "$DOCKER_CALLS"
  # A scan connects to the node name, so it is the container's.
  [[ $(grep -cE '^exec -e PMM_AGENT_SETUP_NODE_ADDRESS=(rs[12]0[123]) -e PMM_AGENT_SETUP_NODE_NAME=\1 -e PMM_AGENT_SETUP_FORCE=1 \1 pmm-agent setup ' "$DOCKER_CALLS") -eq 6 ]]
  [[ $(grep -c 'mongodb_uri' "$DOCKER_CALLS") -eq 4 ]]
  ! grep -Eq '^exec --user root rs[12]03 .*mongodb_uri' "$DOCKER_CALLS" || false
  [[ $(grep -n 'mongodb_uri' "$DOCKER_CALLS" | head -1 | cut -d: -f1) -gt $(grep -n 'createUser({ user: "pmm"' "$DOCKER_CALLS" | head -1 | cut -d: -f1) ]]

  : >"$DOCKER_CALLS"
  # shellcheck disable=SC2329,SC2317
  psmdb_traffic() { :; }
  OPERATIONS_PYTHON=missing
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=sharding,OL_VERSION=8,OPERATIONS=true'
  dispatch_setup
  [[ $(grep -c "^exec --user root [a-z0-9]* dnf install -y --disablerepo=\* --enablerepo=ol8_baseos_latest --enablerepo=ol8_appstream python3 python3-pip iproute\$" "$DOCKER_CALLS") -eq 10 ]]
  [[ $(grep -c 'python3 -m venv' "$DOCKER_CALLS") -eq 20 ]]
  [[ $(grep -c 'mongodb_uri' "$DOCKER_CALLS") -eq 10 ]]
  grep -q '^exec -e PMM_AGENT_SETUP_NODE_ADDRESS=mongos -e PMM_AGENT_SETUP_NODE_NAME=mongos -e PMM_AGENT_SETUP_FORCE=1 mongos pmm-agent setup ' "$DOCKER_CALLS"
  grep -Fq 'exec --user root mongos sh -ceu umask 077; echo mongodb://pmm:pmmpass@mongos:27017 >/root/.mongodb_uri' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb=8.0,SETUP_TYPE=standalone_no_pbm,OPERATIONS=true'
  run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *'PSMDB OPERATIONS=true needs the writable cgroups of the replica set or sharded containers, which SETUP_TYPE=standalone_no_pbm does not give.'* ]]
  ! grep -Eq '^(run|compose|tag) ' "$DOCKER_CALLS" || false
}

@test "an Operations node fails its setup when python3 cannot build the venv a scan runs in" {
  # shellcheck disable=SC2329,SC2317
  docker() {
    [[ $* != *'python3 -m venv'* ]] || { printf 'The virtual environment was not created successfully because ensurepip is not available.\n' >&2; return 1; }
  }
  run psmdb_operations_node rs101 9
  [[ $status -ne 0 ]]
  [[ $output == *'python3 on rs101 cannot build the venv an Operations for MongoDB scan runs in.'* ]]
}

@test "PSMDB passes QUERY_SOURCE=none through and rejects an unknown query source" {
  stub_prebaked_docker
  record_compose_config_dirs
  parse_database_spec 'psmdb,SETUP_TYPE=pss,QUERY_SOURCE=none,MINIO=false'
  dispatch_setup
  grep -q '^config rs= rs1= rs2= cfg= mongos=$' "$DOCKER_CALLS"
  [[ $(grep -c '^exec rs10[123] pmm-admin add mongodb --enable-all-collectors --query-source=none ' "$DOCKER_CALLS") -eq 3 ]]

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb,SETUP_TYPE=pss,QUERY_SOURCE=slowlog'
  run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *"Unsupported PSMDB QUERY_SOURCE 'slowlog'."* ]]
  ! grep -q '^compose ' "$DOCKER_CALLS" || false
}

@test "PSMDB sharding with HOT_SHARD and SCAN_SHARD starts the single-shard loads before any member is added to PMM" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  psmdb_traffic() { printf 'traffic\n' >>"$DOCKER_CALLS"; }
  # shellcheck disable=SC2329,SC2317,SC2154 # hot_shard is setup_psmdb's local
  psmdb_hot_shard_traffic() { printf 'hot %s\n' "$hot_shard" >>"$DOCKER_CALLS"; }
  # shellcheck disable=SC2329,SC2317,SC2154 # scan_shard is setup_psmdb's local
  psmdb_scan_shard_traffic() { printf 'scan %s\n' "$scan_shard" >>"$DOCKER_CALLS"; }
  parse_database_spec 'psmdb,SETUP_TYPE=sharding,HOT_SHARD=RS2,SCAN_SHARD=rs1'
  dispatch_setup
  [[ $(grep -E '^(traffic|hot|scan)' "$DOCKER_CALLS" | paste -sd ' ') == 'hot rs2 scan rs1 traffic' ]]
  # Every sample PMM records then carries the loads, and the scan seed's inserts are never scraped.
  (($(grep -n '^scan rs1$' "$DOCKER_CALLS" | cut -d: -f1) < $(grep -n 'pmm-admin add mongodb' "$DOCKER_CALLS" | head -1 | cut -d: -f1)))

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb,SETUP_TYPE=sharding,SCAN_SHARD=rs2'
  dispatch_setup
  [[ $(grep -E '^(traffic|hot|scan)' "$DOCKER_CALLS" | paste -sd ' ') == 'scan rs2 traffic' ]]

  : >"$DOCKER_CALLS"
  parse_database_spec 'psmdb,SETUP_TYPE=sharding'
  dispatch_setup
  [[ $(grep -E '^(traffic|hot|scan)' "$DOCKER_CALLS" | paste -sd ' ') == 'traffic' ]]
}

@test "PSMDB HOT_SHARD and SCAN_SHARD are refused off the sharded cluster and for an unknown shard, before anything starts" {
  stub_prebaked_docker
  parse_database_spec 'psmdb,SETUP_TYPE=pss,HOT_SHARD=rs1'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PSMDB HOT_SHARD needs SETUP_TYPE=sharding, got 'pss'."* ]]

  parse_database_spec 'psmdb,SETUP_TYPE=sharding,HOT_SHARD=rs3'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PSMDB HOT_SHARD must be rs1 or rs2, got 'rs3'."* ]]

  parse_database_spec 'psmdb,SETUP_TYPE=psa,SCAN_SHARD=rs2'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PSMDB SCAN_SHARD needs SETUP_TYPE=sharding, got 'psa'."* ]]

  parse_database_spec 'psmdb,SETUP_TYPE=sharding,HOT_SHARD=rs1,SCAN_SHARD=rscfg'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PSMDB SCAN_SHARD must be rs1 or rs2, got 'rscfg'."* ]]
  [[ ! -s $DOCKER_CALLS ]]
}

@test "generate_shard_write_traffic.sh pins the database to the shard and starts its write loop on mongos" {
  local script=$QA_INTEGRATION_ROOT/pmm_psmdb-pbm_setup/generate_shard_write_traffic.sh
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/docker" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$CALLS"
if [[ $1 == exec && $2 == -i ]]; then
  cat >>"$CALLS"
fi
if [[ -n ${FAIL_ON:-} && $* == *"$FAIL_ON"* ]]; then
  exit 1
fi
STUB
  chmod +x "$BATS_TEST_TMPDIR/bin/docker"
  export CALLS=$BATS_TEST_TMPDIR/calls PATH=$BATS_TEST_TMPDIR/bin:$PATH

  TARGET_SHARD=rs1 run bash "$script"
  [[ $status -eq 0 ]]
  grep -Fq "const shard = 'rs1', name = 'hot_rs1'" "$CALLS"
  grep -Fq 'db.adminCommand({ movePrimary: name, to: shard })' "$CALLS"
  grep -Fq 'exec -i mongos sh -c cat >/tmp/shard_write_traffic_rs1.js' "$CALLS"
  grep -Fq 'var LOAD = "write", CONTINUOUS = true, DURATION_MS = 300000, INTERVAL_MS = 20, DATABASE = "hot_rs1", SCAN_DOCS = 20000;' "$CALLS"
  grep -Fq 'writes.insertOne({ _id: id, seq: i, ts: new Date(), payload: "w".repeat(256) }, W1);' "$CALLS"
  ! grep -Fq 'scans.find(' "$CALLS" || false
  grep -Fxq "exec -d mongos sh -c mongosh 'mongodb://root:root@localhost' --quiet /tmp/shard_write_traffic_rs1.js >>/tmp/shard_write_traffic_rs1.log 2>&1" "$CALLS"

  : >"$CALLS"
  TARGET_SHARD=rs2 FAIL_ON=movePrimary run bash "$script"
  [[ $status -ne 0 ]]
  ! grep -q '^exec -d' "$CALLS" || false

  : >"$CALLS"
  TARGET_SHARD=rs2 LOAD=scan run bash "$script"
  [[ $status -eq 0 ]]
  grep -Fq "const shard = 'rs2', name = 'hot_rs2', load = 'scan', docs = 20000" "$CALLS"
  grep -Fq 'scans.insertMany(' "$CALLS"
  grep -Fq 'exec -i mongos sh -c cat >/tmp/shard_scan_traffic_rs2.js' "$CALLS"
  grep -Fq 'var LOAD = "scan", CONTINUOUS = true, DURATION_MS = 300000, INTERVAL_MS = 50, DATABASE = "hot_rs2", SCAN_DOCS = 20000;' "$CALLS"
  grep -Fq 'scans.find({ seq: SCAN_DOCS - 1 }).itcount();' "$CALLS"
  ! grep -Fq 'writes.insertOne' "$CALLS" || false
  grep -Fxq "exec -d mongos sh -c mongosh 'mongodb://root:root@localhost' --quiet /tmp/shard_scan_traffic_rs2.js >>/tmp/shard_scan_traffic_rs2.log 2>&1" "$CALLS"

  : >"$CALLS"
  TARGET_SHARD='rs1; rm -rf /' run bash "$script"
  [[ $status -eq 1 && $output == *'TARGET_SHARD must name a shard'* ]]
  [[ ! -s $CALLS ]]

  for bad in 'LOAD=read' 'SCAN_DOCS=0' 'SCAN_DOCS=1e4'; do
    env "$bad" TARGET_SHARD=rs1 bash "$script" </dev/null >"$BATS_TEST_TMPDIR/out" 2>&1 && false
    grep -Eq 'LOAD must be write or scan|SCAN_DOCS must be a whole number above 0' "$BATS_TEST_TMPDIR/out"
  done
  [[ ! -s $CALLS ]]
}

@test "SSL PSMDB runs the TLS stack on the prebaked image without writing the password to disk" {
  stub_prebaked_docker
  # shellcheck disable=SC2329
  ssl_psmdb_certs() { :; }
  PMM_SERVER_PASSWORD=$'quote" slash\\ newline\nvalue'
  parse_database_spec 'ssl_psmdb=latest'
  dispatch_setup

  ! grep -q 'replica_member/local' "$DOCKER_CALLS" || false
  grep -q '^    image: pmm-qa/psmdb:8.3-ol9$' "$BATS_TEST_TMPDIR/override.yml"
  ! grep -q 'minio createbucket' "$DOCKER_CALLS" || false
  # shellcheck disable=SC2016
  grep -Fq 'PMM_AGENT_SERVER_PASSWORD: "${ADMIN_PASSWORD}"' "$BATS_TEST_TMPDIR/override.yml"
  grep -A1 -q '^  kerberos:$' "$BATS_TEST_TMPDIR/override.yml"
  ! grep -Fq 'slash' "$BATS_TEST_TMPDIR/override.yml" || false
  [[ ! -e $(dirname "$(cat "$BATS_TEST_TMPDIR/override.path")") ]]
  grep -q -- ' --server-insecure-tls --force$' "$DOCKER_CALLS"
  grep -Eq '^exec psmdb-server pmm-admin add mongodb psmdb-server_[0-9]+ --agent-password=mypass --username=pmm_mongodb --password=5M\]\(Q%q/U\+YQ<\^m --host psmdb-server --port 27017 --tls --tls-certificate-key-file=/mongodb_certs/client.pem --tls-ca-file=/mongodb_certs/ca-certs.pem --cluster=mycluster$' "$DOCKER_CALLS"
}

@test "PXC runs in one container and registers its nodes and ProxySQL as the playbook did" {
  stub_prebaked_docker
  SHARD_NAME=ps-gr-pxc-valkey
  parse_database_spec 'PXC=8.4,QUERY_SOURCE=slowlog'
  dispatch_setup

  grep -q -- '^run --detach --name pxc_proxysql_pmm_8.4 --hostname pxc_proxysql_pmm_8.4 --label pmm-qa.engine=pxc --network pmm-qa --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock pmm-qa/pxc-proxysql:8.4$' "$DOCKER_CALLS"
  grep -q '^exec --user root pxc_proxysql_pmm_8.4 pmm_pxc start$' "$DOCKER_CALLS"
  grep -q -- '^exec --user root pxc_proxysql_pmm_8.4 pmm-agent setup .* pxc_proxysql_pmm_8.4 container pxc_proxysql_pmm_8_4-ps-gr-pxc-valkey$' "$DOCKER_CALLS"
  [[ $(grep -c "SET GLOBAL log_slow_rate_limit=1" "$DOCKER_CALLS") -eq 3 ]]
  grep -Eq -- '^exec pxc_proxysql_pmm_8.4 pmm-admin add mysql --query-source=slowlog --username=admin --password=admin --host=127.0.0.1 --port=3308 --environment=pxc-dev --cluster=pxc-dev-cluster --replication-set=pxc-repl pxc_node__3_[0-9]+$' "$DOCKER_CALLS"
  grep -Eq -- '^exec pxc_proxysql_pmm_8.4 pmm-admin add proxysql --username=admin --password=admin --service-name=my-new-proxysql_pxc_proxysql_pmm_8.4_[0-9]+ --host=127.0.0.1 --port=6032$' "$DOCKER_CALLS"
  grep -q -- '--mysql-host=127.0.0.1 --mysql-port=6033' "$DOCKER_CALLS"
}

@test "a prebaked setup fails when node_exporter never reaches Running" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  sleep() { :; }
  NODE_EXPORTER_STATE=Waiting
  parse_database_spec 'pxc=8.4'
  run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *'node_exporter is not running on pxc_proxysql_pmm_8.4.'* ]]
  grep -q "grep -i node_exporter '/pmm-agent.log'" "$DOCKER_CALLS"

  NODE_EXPORTER_STATE=Running
  : >"$DOCKER_CALLS"
  run dispatch_setup
  [[ $status -eq 0 ]]
  [[ $output == *'agent-status pxc_proxysql_pmm_8.4: node_exporter Running'* ]]
}

@test "a PXC tarball builds its own image tag, and ProxySQL overrides are refused" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  docker() {
    printf '%s\n' "$*" >>"$DOCKER_CALLS"
    [[ $1 != image ]]
  }
  build_pxc_proxysql_image 8.0 https://example.com/pxc.tar.gz
  grep -Eq -- '--build-arg PXC_VERSION=8.0 --build-arg PROXYSQL_PACKAGE= --build-arg PXC_TARBALL=https://example.com/pxc.tar.gz --label org.opencontainers.image.source=https://github.com/percona/pmm -t pmm-qa/pxc-proxysql:8.0-tb[0-9a-f]{8} ' "$DOCKER_CALLS"
  build_pxc_proxysql_image 9.7
  grep -q -- 'PROXYSQL_PACKAGE=https://github.com/sysown/proxysql/releases/download/v3.0.11/proxysql-3.0.11-1-almalinux9.x86_64.rpm --build-arg PXC_TARBALL= --label org.opencontainers.image.source=https://github.com/percona/pmm -t pmm-qa/pxc-proxysql:9.7 ' "$DOCKER_CALLS"

  parse_database_spec 'pxc=8.0'
  PROXYSQL_VERSION=3 run dispatch_setup
  [[ $status -ne 0 ]]
  [[ $output == *'PROXYSQL_VERSION and PROXYSQL_PACKAGE are not supported'* ]]
}

@test "Valkey cluster runs six prebaked nodes and registers them as valkey-cluster.yml did" {
  stub_prebaked_docker
  parse_database_spec 'valkey=7'
  dispatch_setup

  grep -q -- '^run --detach --name valkey-primary-1 --hostname valkey-primary-1-node .*--publish 6379:6379 --volume valkey-primary-1-data:/data --cgroupns=host .* pmm-qa/valkey:7$' "$DOCKER_CALLS"
  grep -q '^exec valkey-server --port 6379 ' "$BATS_TEST_TMPDIR/stdin/valkey-primary-1"
  grep -Fq -- "--save 900\ 1\ 300\ 10\ 60\ 10000 " "$BATS_TEST_TMPDIR/stdin/valkey-primary-1"
  grep -q -- '^run --detach --name valkey-replica-4 .*--publish 6385:6379 ' "$DOCKER_CALLS"
  grep -q -- '--cluster-enabled yes' "$BATS_TEST_TMPDIR/stdin/valkey-replica-4"
  [[ $(grep -c 'systemctl enable -q --now valkey' "$DOCKER_CALLS") -eq 6 ]]
  grep -q -- '--cluster create valkey-primary-1:6379 valkey-primary-2:6379 valkey-primary-3:6379 valkey-replica-4:6379 valkey-replica-5:6379 valkey-replica-6:6379 --cluster-replicas 1 --cluster-yes$' "$DOCKER_CALLS"
  grep -q -- ' valkey-replica-5 container valkey-replica-5-node$' "$DOCKER_CALLS"
  grep -q -- '^exec valkey-replica-5 pmm-admin add valkey --service-name=valkey-replica-5-svc --cluster=valkey-native-cluster --custom-labels=role=replica --environment=valkey-test --username=default --password=VKvl41568AsE --host=valkey-replica-5 --port=6379$' "$DOCKER_CALLS"
}

@test "Valkey waits for a container's systemd bus before starting the valkey unit" {
  stub_prebaked_docker
  eval "stubbed_$(declare -f docker)"
  # shellcheck disable=SC2329,SC2317
  sleep() { :; }
  # shellcheck disable=SC2329,SC2317
  docker() {
    if [[ $1 == exec && $* == *'systemctl enable -q --now valkey'* && ! -e $BATS_TEST_TMPDIR/bus.$2 ]]; then
      : >"$BATS_TEST_TMPDIR/bus.$2"
      printf '%s\n' "$*" >>"$DOCKER_CALLS"
      echo 'Failed to connect to bus: No such file or directory' >&2
      return 1
    fi
    stubbed_docker "$@"
  }
  parse_database_spec 'valkey=7'
  run dispatch_setup

  [[ $status -eq 0 ]]
  [[ $(find "$BATS_TEST_TMPDIR" -maxdepth 1 -name 'bus.valkey-*' | wc -l) -eq 6 ]]
  [[ $(grep -c 'systemctl enable -q --now valkey' "$DOCKER_CALLS") -eq 12 ]]
}

@test "Valkey skips encryption on a client older than 3.7 and reports every node" {
  stub_prebaked_docker
  parse_database_spec 'valkey=7,ENCRYPTED_CLIENT_CONFIG=true,CLIENT_VERSION=3.6.0'
  run dispatch_setup

  [[ $status -eq 0 ]]
  [[ $(grep -c 'openssl genpkey' "$DOCKER_CALLS") -eq 0 ]]
  [[ $(grep -c '^agent-status valkey-' <<<"$output") -ge 6 ]]
  [[ $output == *'agent-status valkey-replica-6: '* ]]
}

@test "Valkey sentinel alias runs the sentinel topology and registers it as valkey-sentinel.yml did" {
  stub_prebaked_docker
  parse_database_spec 'valkey=8,SETUP_TYPE=sentinels'
  dispatch_setup

  grep -q -- '^run --detach --name valkey-replica-2 .*--publish 6381:6379 ' "$DOCKER_CALLS"
  grep -q -- '--replicaof valkey-primary 6379 $' "$BATS_TEST_TMPDIR/stdin/valkey-replica-2"
  grep -Fq 'exec\ valkey-sentinel\ /data/sentinel.conf' "$BATS_TEST_TMPDIR/stdin/sentinel-3"
  grep -q -- '^run --detach --name sentinel-3 --hostname sentinel-3-node .*--publish 26381:26379 ' "$DOCKER_CALLS"
  grep -q -- '^exec valkey-replica-1 pmm-admin add valkey --service-name=valkey-replica1-svc --cluster=valkey-cluster --replication-set=valkey-repl --custom-labels=role=replica ' "$DOCKER_CALLS"
  grep -q -- '^exec sentinel-2 pmm-admin add valkey --service-name=sentinel2-svc --cluster=valkey-cluster --custom-labels=role=sentinel .*--port=26379$' "$DOCKER_CALLS"
}

@test "SSL MySQL runs Percona Server on the PS image, requiring TLS, and registers over TLS" {
  stub_prebaked_docker
  SHARD_NAME=nightly-shard
  parse_database_spec 'ssl_mysql=8.4'
  dispatch_setup

  grep -q -- '^run --detach --name mysql_ssl_8.4 --hostname mysql_ssl_8.4 --user root .*--network mysql_ssl_8.4_network .* pmm-qa/ps:8.4$' "$DOCKER_CALLS"
  grep -q '^require-secure-transport=ON$' "$BATS_TEST_TMPDIR/stdin/mysql_ssl_8.4"
  grep -q '^log-slow-replica-statements=ON$' "$BATS_TEST_TMPDIR/stdin/mysql_ssl_8.4"
  grep -q '^network connect pmm-qa mysql_ssl_8.4$' "$DOCKER_CALLS"
  grep -Fq "CREATE USER 'pmm_tls'@'%' REQUIRE X509" "$DOCKER_CALLS"
  grep -q -- ' mysql_ssl_8.4 container mysql_ssl_8.4-nightly-shard$' "$DOCKER_CALLS"
  grep -Eq '^exec mysql_ssl_8.4 pmm-admin add mysql --username=pmm --password=pmm --query-source=perfschema --tls --tls-skip-verify --tls-ca=/var/lib/mysql/ca.pem --tls-cert=/var/lib/mysql/client-cert.pem --tls-key=/var/lib/mysql/client-key.pem mysql_ssl_8.4_ssl_service_[0-9]+$' "$DOCKER_CALLS"
  grep -q '^cp mysql_ssl_8.4:/var/lib/mysql/client-key.pem .*/pmm_qa/tls-ssl-setup/mysql/8.4/client-key.pem$' "$DOCKER_CALLS"
}

@test "SSL PDPGSQL makes its own certificates, requires SSL, registers over TLS and copies the client certificates out" {
  stub_prebaked_docker
  parse_database_spec 'ssl_pdpgsql=16'
  dispatch_setup

  grep -Pzq "sed -i -E '/\^host\[\[:space:\]\]/d' /var/lib/pgsql/16/data/pg_hba\.conf\n\s*service postgresql start" "$DOCKER_CALLS"
  grep -q '^network create pdpgsql_pgsm_ssl_16_network$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name pdpgsql_pgsm_ssl_16 .*--network pdpgsql_pgsm_ssl_16_network --cgroupns=host .* pmm-qa/ssl-pdpgsql:16$' "$DOCKER_CALLS"
  grep -q 'cp -a /artifacts/certificates/. /var/lib/pgsql/16/data/' "$DOCKER_CALLS"
  grep -q '^network connect pmm-qa pdpgsql_pgsm_ssl_16$' "$DOCKER_CALLS"
  grep -q 'bash create_certs.sh' "$DOCKER_CALLS"
  grep -Eq '^exec pdpgsql_pgsm_ssl_16 pmm-admin add postgresql --username=pmm --password=pmm --query-source=pgstatements --tls --tls-ca-file=./certificates/ca.crt --tls-cert-file=./certificates/client.crt --tls-key-file=./certificates/client.pem pdpgsql_pgsm_ssl_16_ssl_service[0-9]+$' "$DOCKER_CALLS"
  grep -q '^cp pdpgsql_pgsm_ssl_16:/artifacts/certificates/client.pem .*/pmm_qa/tls-ssl-setup/postgres/16/client.pem$' "$DOCKER_CALLS"
}

@test "External runs both exporters on the prebaked image and registers them as external_setup.yml did" {
  stub_prebaked_docker
  SHARD_NAME=nightly-shard
  REDIS_VERSION=1.14.0
  NODE_PROCESS_VERSION=0.7.5
  parse_database_spec external
  dispatch_setup

  grep -q '^image inspect pmm-qa/external:1.14.0-0.7.5$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name redis_container .*--publish 6379:6379 redis --requirepass oFukiBRg7GujAJXq3tmd$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name external_pmm --hostname external_pmm .*--network pmm-qa --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock --privileged pmm-qa/external:1.14.0-0.7.5$' "$DOCKER_CALLS"
  grep -q -- '--web.listen-address=:42200 >/redis.log' "$DOCKER_CALLS"
  grep -q -- ' external_pmm container external_pmm-nightly-shard$' "$DOCKER_CALLS"
  grep -Eq '^exec external_pmm pmm-admin add external --listen-port=42200 --group=redis --service-name=redis_external_service_([0-9]+)$' "$DOCKER_CALLS"
  grep -Eq '^exec external_pmm pmm-admin add external --listen-port=9256 --group=processes --service-name=nodeprocess_service_[0-9]+$' "$DOCKER_CALLS"
}

@test "PCSM syncs rs-src to rs-tgt with an HA pair and registers every member and instance" {
  local source_uri='mongodb://pcsm_source:pcsmpass@pcsm-src-1:27017/?replicaSet=rs-src'
  local target_uri='mongodb://pcsm_target:pcsmpass@pcsm-tgt-1:27017/?replicaSet=rs-tgt'
  stub_prebaked_docker
  SHARD_NAME=nightly
  parse_database_spec pcsm
  dispatch_setup

  grep -q '^image inspect pmm-qa/pcsm:1.0.0$' "$DOCKER_CALLS"
  grep -q '^rm -fv pcsm-src-1 pcsm-src-2 pcsm-src-3 pcsm-tgt-1 pcsm-tgt-2 pcsm-tgt-3 pcsm-1 pcsm-2 pcsm-3$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name pcsm-src-1 --hostname pcsm-src-1 --label pmm-qa.engine=pcsm --network pmm-qa pmm-qa/psmdb:8.0-ol9 mongod --replSet rs-src --bind_ip_all --keyFile /etc/keyfile$' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name pcsm-tgt-1 .* pmm-qa/psmdb:8.0-ol9 mongod --replSet rs-tgt ' "$DOCKER_CALLS"
  [[ $(grep -c '^run --detach --name pcsm-src-2 ' "$DOCKER_CALLS") -eq 0 ]]
  grep -Fq 'rs.initiate({ _id: "rs-src", members: [{ _id: 0, host: "pcsm-src-1:27017", priority: 2 }] })' "$DOCKER_CALLS"
  grep -Fq 'createUser({ user: "pcsm_source", pwd: "pcsmpass", roles: ["backup", "clusterMonitor", "readAnyDatabase"] })' "$DOCKER_CALLS"
  grep -Fq 'createUser({ user: "pcsm_target", pwd: "pcsmpass", roles: ["restore", "clusterMonitor", "clusterManager", "readWriteAnyDatabase"] })' "$DOCKER_CALLS"
  grep -Fq -- "run --detach --name pcsm-2 --hostname pcsm-2 --label pmm-qa.engine=pcsm --network pmm-qa --env PCSM_SOURCE_URI=$source_uri --env PCSM_TARGET_URI=$target_uri --env PCSM_GROUP_NAME=pcsm-sync-1 pmm-qa/pcsm:1.0.0" "$DOCKER_CALLS"
  [[ $(grep -c '^exec --detach pcsm-[12] sh -c exec pcsm >>/var/log/pcsm.log 2>&1$' "$DOCKER_CALLS") -eq 2 ]]
  grep -q -- ' pcsm-tgt-1 container pcsm-tgt-1-nightly$' "$DOCKER_CALLS"
  grep -q -- ' pcsm-2 container pcsm-2-nightly$' "$DOCKER_CALLS"
  grep -q -- '^exec pcsm-src-1 pmm-admin add mongodb --enable-all-collectors --username=pmm --password=pmmpass --host=pcsm-src-1 --port=27017 --environment=pcsm-dev --cluster=rs-src --replication-set=rs-src pcsm-src-1$' "$DOCKER_CALLS"
  grep -q -- '^exec pcsm-tgt-1 pmm-admin add mongodb .* --cluster=rs-tgt --replication-set=rs-tgt pcsm-tgt-1$' "$DOCKER_CALLS"
  grep -q -- '^exec pcsm-2 pmm-admin add external --service-name=pcsm-2 --group=pcsm --cluster=pcsm-sync-1 --environment=pcsm-dev --listen-port=2242 --metrics-path=/metrics --scheme=http --metrics-mode=push$' "$DOCKER_CALLS"
  grep -q '^exec pcsm-1 pcsm start$' "$DOCKER_CALLS"
  ! grep -q '^exec pcsm-2 pcsm start$' "$DOCKER_CALLS" || false
  grep -q '^exec pcsm-1 sh -c pcsm status | jq -e ' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # literal container-shell $ expansions
  grep -Fq 'exec pcsm-src-1 sh -c [ -f /tmp/pcsm-workload.pid ] && kill "$(cat /tmp/pcsm-workload.pid)" 2>/dev/null; rm -f /tmp/pcsm-workload.pid' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # literal container-shell $ expansions
  grep -Fq 'exec --detach pcsm-src-1 sh -c echo $$ >/tmp/pcsm-workload.pid; exec mongo --quiet "$0" --eval "$1" mongodb://root:root@127.0.0.1:27017/admin const orders = db.getSiblingDB("pcsm_qa").orders; while (true)' "$DOCKER_CALLS"
  ! grep -q 'pkill -x pcsm$' "$DOCKER_CALLS" || false
}

@test "PCSM with HANDOVER makes every instance ACTIVE in turn while the workload runs, then clones again" {
  local start='sh -c exec pcsm >>/var/log/pcsm.log 2>&1'
  local -a handover expected
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  sleep() { printf 'sleep %s\n' "$*" >>"$DOCKER_CALLS"; }
  parse_database_spec 'pcsm,INSTANCES=3,HANDOVER=true'
  dispatch_setup

  mapfile -t handover < <(sed -n '/^exec --detach pcsm-src-1 sh -c echo .*while (true)/,$p' "$DOCKER_CALLS" |
    grep -E '^(exec pcsm-[1-3] (pkill -x pcsm|pcsm reset|pcsm start)|exec --detach pcsm-[1-3] sh -c exec pcsm |sleep 60)|checkpoints\.findOne|dropDatabase' |
    sed -e 's/^exec -i pcsm-tgt-1 mongo .*checkpoints\.findOne.*/checkpoint/' -e 's/^exec -i pcsm-tgt-1 mongo .*dropDatabase.*/drop/')
  expected=(
    'sleep 60' checkpoint
    'exec pcsm-1 pkill -x pcsm' 'exec pcsm-3 pkill -x pcsm' 'sleep 60' "exec --detach pcsm-1 $start" "exec --detach pcsm-3 $start"
    'exec pcsm-1 pkill -x pcsm' 'exec pcsm-2 pkill -x pcsm' 'sleep 60' "exec --detach pcsm-1 $start" "exec --detach pcsm-2 $start"
    'exec pcsm-1 pkill -x pcsm' 'exec pcsm-2 pkill -x pcsm' 'exec pcsm-3 pkill -x pcsm' 'exec pcsm-1 pcsm reset' drop
    "exec --detach pcsm-1 $start" "exec --detach pcsm-2 $start" "exec --detach pcsm-3 $start" 'exec pcsm-1 pcsm start'
  )
  [[ $(printf '%s\n' "${handover[@]}") == "$(printf '%s\n' "${expected[@]}")" ]]
  grep -Fq 'db.adminCommand({ listDatabases: 1, nameOnly: true }).databases.map((d) => d.name).filter((n) => !["admin", "config", "local", "percona_clustersync_mongodb"].includes(n)).forEach((n) => db.getSiblingDB(n).dropDatabase())' "$DOCKER_CALLS"
  [[ $(grep -c '^exec pcsm-1 sh -c pcsm status | jq -e ' "$DOCKER_CALLS") -eq 2 ]]

  parse_database_spec 'pcsm,INSTANCES=1,HANDOVER=true'
  run dispatch_setup
  [[ $status -ne 0 && $output == *'PCSM HANDOVER needs INSTANCES of 2 or 3.'* ]]
}

@test "PCSM HANDOVER prints every instance's log and the checkpoint when the clone never checkpoints" {
  stub_prebaked_docker
  # shellcheck disable=SC2329,SC2317
  sleep() { :; }
  PCSM_CHECKPOINT=running
  parse_database_spec 'pcsm,INSTANCES=2,HANDOVER=true'
  run dispatch_setup

  [[ $status -ne 0 && $output == *'PCSM saved no checkpoint of the finished clone.'* ]]
  [[ $output == *'ACTIVE PCSM instance before the wait: pcsm-1'* ]]
  [[ $(grep -c '^exec pcsm-[12] tail -40 /var/log/pcsm.log$' "$DOCKER_CALLS") -eq 2 ]]
  grep -Fq 'printjson(db.getSiblingDB("percona_clustersync_mongodb").checkpoints.findOne({ _id: "pcsm" }))' "$DOCKER_CALLS"
  ! grep -q 'pkill -x pcsm$' "$DOCKER_CALLS" || false
}

@test "PCSM honours NODES_COUNT, INSTANCES and a cross-version sync, and refuses one PCSM cannot run" {
  stub_prebaked_docker
  parse_database_spec 'pcsm,SOURCE_VERSION=7.0,TARGET_VERSION=8.0,NODES_COUNT=3,INSTANCES=1'
  dispatch_setup

  grep -q -- '^run --detach --name pcsm-src-3 .* pmm-qa/psmdb:7.0-ol9 mongod --replSet rs-src ' "$DOCKER_CALLS"
  grep -q -- '^run --detach --name pcsm-tgt-3 .* pmm-qa/psmdb:8.0-ol9 mongod --replSet rs-tgt ' "$DOCKER_CALLS"
  grep -Fq '{ _id: 2, host: "pcsm-src-3:27017", priority: 1 }' "$DOCKER_CALLS"
  grep -Fq -- '--env PCSM_SOURCE_URI=mongodb://pcsm_source:pcsmpass@pcsm-src-1:27017,pcsm-src-2:27017,pcsm-src-3:27017/?replicaSet=rs-src ' "$DOCKER_CALLS"
  [[ $(grep -c '^run --detach --name pcsm-[0-9] ' "$DOCKER_CALLS") -eq 1 ]]
  grep -q '^exec pcsm-1 pcsm start$' "$DOCKER_CALLS"

  : >"$DOCKER_CALLS"
  parse_database_spec 'pcsm,SOURCE_VERSION=8.0,TARGET_VERSION=7.0'
  run dispatch_setup
  [[ $status -ne 0 && $output == *'PCSM cannot sync PSMDB 8.0 to an older 7.0.'* ]]
  parse_database_spec 'pcsm,SOURCE_VERSION=6.0,TARGET_VERSION=8.0'
  run dispatch_setup
  [[ $status -ne 0 && $output == *'PCSM syncs PSMDB 6.0 only to the same or the next major, not 8.0.'* ]]
  parse_database_spec 'pcsm,TARGET_VERSION=8.3'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"Unsupported PCSM TARGET_VERSION '8.3': PCSM syncs PSMDB 6.0, 7.0 and 8.0."* ]]
  parse_database_spec 'pcsm,INSTANCES=4'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"Unsupported PCSM INSTANCES '4': use 1 to 3."* ]]
  parse_database_spec 'pcsm,NODES_COUNT=0'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"Unsupported PCSM NODES_COUNT '0': use 1 to 3."* ]]
  parse_database_spec 'pcsm,CLIENT_VERSION=pmm3-rc'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PCSM installs PMM Client from a tarball (the pcsm image has no dnf): use a tarball CLIENT_VERSION, not 'pmm3-rc'."* ]]
  [[ ! -s $DOCKER_CALLS ]]
}

@test "PCSM with SOURCE=psmdb migrates the PSMDB replica set and registers only the target and PCSM" {
  local root_uri='mongodb://root:root@127.0.0.1:27017/admin?replicaSet=rs'
  stub_prebaked_docker
  parse_database_spec 'pcsm,SOURCE=psmdb'
  dispatch_setup

  ! grep -q '^run --detach --name pcsm-src-' "$DOCKER_CALLS" || false
  grep -q -- '^run --detach --name pcsm-tgt-1 .* pmm-qa/psmdb:8.0-ol9 mongod --replSet rs-tgt ' "$DOCKER_CALLS"
  grep -Fq "exec -i rs101 mongo --quiet $root_uri --eval const admin = db.getSiblingDB(\"admin\"); admin.getUser(\"pcsm_source\") || admin.createUser({ user: \"pcsm_source\"" "$DOCKER_CALLS"
  grep -Fq "exec -i rs101 mongo --quiet $root_uri --eval const orders = db.getSiblingDB(\"pcsm_qa\").orders;" "$DOCKER_CALLS"
  grep -Fq -- '--env PCSM_SOURCE_URI=mongodb://pcsm_source:pcsmpass@rs101:27017,rs102:27017,rs103:27017/?replicaSet=rs ' "$DOCKER_CALLS"
  ! grep -q '^exec rs10[1-3] pmm-admin add' "$DOCKER_CALLS" || false
  ! grep -q -- '--cluster=rs-src' "$DOCKER_CALLS" || false
  grep -q -- '^exec pcsm-tgt-1 pmm-admin add mongodb .* --cluster=rs-tgt --replication-set=rs-tgt pcsm-tgt-1$' "$DOCKER_CALLS"
  grep -q '^exec pcsm-1 pcsm start$' "$DOCKER_CALLS"
  # shellcheck disable=SC2016 # literal container-shell $ expansions
  grep -Fq 'exec rs101 sh -c [ -f /tmp/pcsm-workload.pid ] && kill "$(cat /tmp/pcsm-workload.pid)" 2>/dev/null; rm -f /tmp/pcsm-workload.pid' "$DOCKER_CALLS"
  grep -Fq "exec --detach rs101 sh -c echo \$\$ >/tmp/pcsm-workload.pid; exec mongo --quiet \"\$0\" --eval \"\$1\" $root_uri const orders = db.getSiblingDB(\"pcsm_qa\").orders; while (true)" "$DOCKER_CALLS"
}

@test "PCSM with SOURCE=psmdb refuses a source it cannot sync before starting a container" {
  stub_prebaked_docker
  parse_database_spec 'pcsm,SOURCE=psmdb'
  PSMDB_SOURCE_PROBE=none run dispatch_setup
  [[ $status -ne 0 && $output == *'PCSM SOURCE=psmdb needs a running --database psmdb replica set (SETUP_TYPE=pss or psa).'* ]]
  PSMDB_SOURCE_PROBE='rs1 8.0.32-14' run dispatch_setup
  [[ $status -ne 0 && $output == *"PCSM SOURCE=psmdb syncs replica set rs, but rs101 is in 'rs1'."* ]]
  PSMDB_SOURCE_PROBE='rs 8.3.1-1' run dispatch_setup
  [[ $status -ne 0 && $output == *"Unsupported PCSM source version '8.3': PCSM syncs PSMDB 6.0, 7.0 and 8.0."* ]]
  parse_database_spec 'pcsm,SOURCE=psmdb,TARGET_VERSION=7.0'
  run dispatch_setup
  [[ $status -ne 0 && $output == *'PCSM cannot sync PSMDB 8.0 to an older 7.0.'* ]]
  parse_database_spec 'pcsm,SOURCE=psmdb,SOURCE_VERSION=7.0'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"PCSM SOURCE_VERSION does not apply to SOURCE=psmdb, which syncs the PSMDB setup's version."* ]]
  parse_database_spec 'pcsm,SOURCE=atlas'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"Unsupported PCSM SOURCE 'atlas': leave it empty for rs-src, or use psmdb."* ]]
  ! grep -q '^run ' "$DOCKER_CALLS" || false
}

@test "HAProxy runs on the prebaked image and registers as haproxy_setup.yml did" {
  stub_prebaked_docker
  SHARD_NAME=extra-pxc-pdpgsql-haproxy
  CLIENT_DEBUG=true
  parse_database_spec haproxy
  dispatch_setup

  grep -q -- '^run --detach --name haproxy_pmm --hostname haproxy_pmm --label pmm-qa.engine=haproxy --network pmm-qa --publish 8404:42100 --cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock --privileged pmm-qa/haproxy:latest$' "$DOCKER_CALLS"
  grep -q '^cp .*/images/haproxy/haproxy.cfg haproxy_pmm:/haproxy.cfg$' "$DOCKER_CALLS"
  grep -q '^exec haproxy_pmm haproxy -f /haproxy.cfg -D$' "$DOCKER_CALLS"
  grep -q -- 'pmm-agent setup .*--debug haproxy_pmm container haproxy_pmm-extra-pxc-pdpgsql-haproxy$' "$DOCKER_CALLS"
  grep -Eq '^exec haproxy_pmm pmm-admin add haproxy --listen-port=42100 --environment=haproxy haproxy_pmm_service_[0-9]+$' "$DOCKER_CALLS"
  grep -q '^exec --detach haproxy_pmm sh -c while true; do curl -s http://127.0.0.1:42100/' "$DOCKER_CALLS"
}

@test "upstream_version reads a PGDG version from the archive once the main host drops it" {
  mkdir -p "$BATS_TEST_TMPDIR/bin"
  cat >"$BATS_TEST_TMPDIR/bin/curl" <<'EOF'
#!/bin/sh
case "$*" in
  *//yum-archive.postgresql.org/14/redhat/rhel-9.7-x86_64/*)
    echo '<a href="postgresql14-server-14.24-1PGDG.rhel9.7.x86_64.rpm">' '<a href="postgresql14-server-14.25-1PGDG.rhel9.7.x86_64.rpm">'
    ;;
  *) exit 22 ;;
esac
EOF
  chmod +x "$BATS_TEST_TMPDIR/bin/curl"

  PATH="$BATS_TEST_TMPDIR/bin:$PATH" run "$FRAMEWORK_DIR/upstream_version" pgsql=14
  [[ $status -eq 0 && $output == 14.25-1 ]]
  PATH="$BATS_TEST_TMPDIR/bin:$PATH" run "$FRAMEWORK_DIR/upstream_version" pgsql=99
  [[ $status -ne 0 && -z $output ]]
}

@test "OPERATIONS_NODES starts labelled targets and fault nodes, each registered under its container name" {
  local systemd='--cgroupns=host --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --tmpfs /run --tmpfs /run/lock --privileged'
  local run='--label pmm-qa.engine=operations-nodes --network pmm-qa --env PMM_AGENT_SETUP_CUSTOM_LABELS'
  stub_prebaked_docker
  SHARD_NAME=nightly
  PSMDB_VERSION=7.0
  OPERATIONS_EARLIER='a1b2c3 old-gone'
  parse_database_spec 'operations_nodes,ROCKY_TARGETS=1,FAULTS=low-disk+crash+db-down+crash+db-auth'
  dispatch_setup

  grep -q '^image inspect pmm-qa/operations-node:rocky9$' "$DOCKER_CALLS"
  grep -q '^image inspect pmm-qa/operations-node:ubuntu24.04$' "$DOCKER_CALLS"
  grep -q '^image inspect pmm-qa/psmdb:7.0-ol9$' "$DOCKER_CALLS"
  grep -qx -- "run --detach --name operations-rocky-1 --hostname operations-rocky-1 $run=operations_e2e_target=install $systemd pmm-qa/operations-node:rocky9" "$DOCKER_CALLS"
  grep -qx -- "run --detach --name operations-ubuntu-1 --hostname operations-ubuntu-1 $run=operations_e2e_target=install $systemd pmm-qa/operations-node:ubuntu24.04" "$DOCKER_CALLS"
  grep -qx -- "run --detach --name operations-fault-low-disk --hostname operations-fault-low-disk $run=operations_e2e_fault=low-disk --tmpfs /var/lib/mongo:size=1g $systemd pmm-qa/operations-node:rocky9" "$DOCKER_CALLS"
  grep -qxF -- "run --detach --name operations-fault-db-down --hostname operations-fault-db-down $run=operations_e2e_fault=db-down --volume $QA_INTEGRATION_ROOT/pmm_psmdb-pbm_setup/conf/mongod-standalone:/etc/mongod $systemd pmm-qa/psmdb:7.0-ol9" "$DOCKER_CALLS"
  [[ $(grep -c '^run --detach --name operations-' "$DOCKER_CALLS") -eq 6 ]]
  grep -qx 'ps -aq --filter label=pmm-qa.engine=operations-nodes' "$DOCKER_CALLS"
  # An earlier run's nodes leave PMM before their containers go, even when one cannot.
  awk '$0 == "exec a1b2c3 pmm-admin unregister --force" { kept = NR }
    $0 == "exec old-gone pmm-admin unregister --force" { gone = NR }
    $0 ~ /^rm -fv operations-rocky-1 .* a1b2c3 old-gone$/ { removed = NR }
    END { exit !(kept && gone && removed > kept && removed > gone) }' "$DOCKER_CALLS"
  # Booted before PMM Client is copied in: Ubuntu's systemd empties /tmp while it boots.
  awk '$0 ~ /^exec operations-ubuntu-1 sh -c state=\$\(systemctl is-system-running --wait/ && !booted { booted = NR }
    $0 ~ /^cp .* operations-ubuntu-1:\/tmp\/pmm-client.tar.gz$/ && !copied { copied = NR }
    END { exit !(booted && copied > booted) }' "$DOCKER_CALLS"
  grep -qx 'exec operations-fault-crash sh -c echo crash >/etc/pmm-qa-scan-fault' "$DOCKER_CALLS"
  grep -q -- 'pmm-agent setup .* operations-ubuntu-1 container operations-ubuntu-1$' "$DOCKER_CALLS"
  [[ $(grep -c '^exec operations-.* rm -rf /tmp/pmm-client /tmp/pmm-client.tar.gz$' "$DOCKER_CALLS") -eq 6 ]]
  grep -q '^exec --user root operations-fault-db-down sh -ceu umask 077; echo mongodb://pmm:pmmpass@operations-fault-db-down:27017 >/root/.mongodb_uri$' "$DOCKER_CALLS"
  # db-auth's wrong password is the URI its scan reads.
  awk '/^exec .*operations-fault-db-auth sh -ceu .*>\/root\/\.mongodb_uri$/ { last = $0 }
    END { exit !(last ~ /mongodb:\/\/pmm:not-the-password@operations-fault-db-auth:27017 /) }' "$DOCKER_CALLS"
  grep -qx 'exec operations-fault-db-down pmm-admin add mongodb --username=pmm --password=pmmpass --host=operations-fault-db-down --port=27017 --cluster=operations-fault-db-down operations-fault-db-down' "$DOCKER_CALLS"
  # Stopped only once its exporter has come up.
  awk '$0 ~ /^exec operations-fault-db-down pmm-admin add mongodb / { added = NR }
    added && !status && $0 == "exec operations-fault-db-down pmm-admin status" { status = NR }
    !stopped && $0 == "exec operations-fault-db-down pkill -STOP -x mongod" { stopped = NR }
    END { exit !(status && stopped > status) }' "$DOCKER_CALLS"
}

@test "OPERATIONS_NODES refuses an unknown fault, a target count past 9, a setup with no node and a client that is no tarball, starting nothing" {
  stub_prebaked_docker
  parse_database_spec 'operations_nodes,FAULTS=crash+nosuch'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"OPERATIONS_NODES has no fault 'nosuch'."* ]]
  parse_database_spec 'operations_nodes,FAULTS=crash hang'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"OPERATIONS_NODES has no fault 'crash hang'."* ]]
  parse_database_spec 'operations_nodes,UBUNTU_TARGETS=10'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"OPERATIONS_NODES UBUNTU_TARGETS must be a number from 0 to 9, got '10'."* ]]
  parse_database_spec 'operations_nodes,ROCKY_TARGETS=0,UBUNTU_TARGETS=0,FAULTS=none'
  run dispatch_setup
  [[ $status -ne 0 && $output == *'OPERATIONS_NODES has no node to start'* ]]
  parse_database_spec 'operations_nodes,UBUNTU_TARGETS=0,FAULTS=no-repo,CLIENT_VERSION=pmm3-rc'
  run dispatch_setup
  [[ $status -ne 0 && $output == *"use a tarball CLIENT_VERSION, not 'pmm3-rc'."* ]]
  ! grep -q '^run ' "$DOCKER_CALLS" || false
}

@test "OPERATIONS_NODES stops before removing anything when it cannot list an earlier run's nodes" {
  stub_prebaked_docker
  OPERATIONS_EARLIER=unlistable
  parse_database_spec 'operations_nodes,UBUNTU_TARGETS=0,FAULTS=none'
  run dispatch_setup
  [[ $status -ne 0 && $output == *'docker ps failed.'* ]]
  ! grep -Eq '^(rm|run) ' "$DOCKER_CALLS" || false
}
