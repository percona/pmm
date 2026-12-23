#!/usr/bin/env bash
# shellcheck disable=SC2034  # each_node and the mysql_* helpers read these arrays by name; shellcheck sees one file at a time.
#
# images/mysql/setup.sh -- PS, MYSQL, MARIADB and SSL_MYSQL, on the prebaked ps, mysql and mariadb images.

readonly MYSQL_ROOT_PASSWORD=GRgrO9301RuF

setup_ps() {
  setup_mysql_family ps PS PS_VERSION
}

# Unlike PS: no NODES_COUNT, MY_ROCKS or BACKUP.
setup_mysql() {
  setup_mysql_family mysql MYSQL MS_VERSION
}

# Single node only, with Performance Schema and its events_statements_current
# consumer on: MariaDB ships both off, Query Analytics and Real-Time Analytics
# read Performance Schema, and RTA takes statement latency, lock time, row
# counts and full scans from that consumer.
setup_mariadb() {
  setup_mysql_family mariadb MARIADB MARIADB_VERSION
}

# SETUP_TYPE selects the topology ('' single, replication, gr); the node count
# is raised to the topology's minimum. Container names, host ports, PMM service
# names and labels are what the tests look up.
# The mysql_* helpers get the setup's settings as CLUSTER, the name of the
# associative array built here: engine, version, setup_type, names, ...
setup_mysql_family() {
  local engine=$1 type=$2 version_env=$3
  local version setup_type client nodes=1 query_source my_rocks=false backup=false encrypted
  local topology='' tarball='' suffix index base_port
  local -a names=() targets=()
  local -A cluster=()
  version=$(resolved_version "$version_env" "$type" "$DB_VERSION")
  setup_type=$(resolve_value "$type" SETUP_TYPE DB_CONFIG)
  setup_type=${setup_type,,}
  client=$(resolved_client_version "$type" DB_CONFIG)
  query_source=$(resolve_value "$type" QUERY_SOURCE DB_CONFIG)
  encrypted=$(resolved_encrypted "$type" "$client")
  if [[ $engine == ps ]]; then
    nodes=$(resolve_value PS NODES_COUNT DB_CONFIG)
    my_rocks=$(bool_string "$(resolve_value PS MY_ROCKS DB_CONFIG)")
    backup=$(bool_string "$(resolve_value PS BACKUP DB_CONFIG)")
  fi
  suffix=$(((RANDOM << 15 | RANDOM) % 100000 + 1))

  [[ $nodes =~ ^[1-9][0-9]*$ ]] || die "$type NODES_COUNT must be a positive integer (got '$nodes')."
  # The catalogue has no SETUP_TYPE for MARIADB, but an exported SETUP_TYPE still reaches resolve_value.
  [[ $engine != mariadb || -z $setup_type ]] || die "MARIADB runs a single node only (got SETUP_TYPE '$setup_type')."
  case $setup_type in
    '') ;;
    replication) topology=_replication nodes=$((nodes < 2 ? 2 : nodes)) ;;
    gr) topology=_gr nodes=$((nodes < 3 ? 3 : nodes)) ;;
    *) die "$type SETUP_TYPE must be empty, replication or gr (got '$setup_type')." ;;
  esac

  for ((index = 1; index <= nodes; index++)); do
    names+=("${engine}_pmm${topology}_${version//./_}_$index")
  done
  if [[ -z $setup_type ]]; then
    targets=("${names[@]}")
  else
    targets=("${names[0]}")
  fi

  step "Prepare image pmm-qa/$engine:$version" ensure_image "$engine" "$version"
  tarball=$(fetch_client_tarball "$client") || die "Could not fetch $client."
  step 'Clean previous run' mysql_cleanup "${engine}_pmm${topology}_${version//./_}_"
  base_port=$(mysql_first_free_port "$nodes") || die 'Could not list the published host ports.'
  cluster=([engine]=$engine [version]=$version [setup_type]=$setup_type [names]="${names[*]}"
    [base_port]=$base_port [my_rocks]=$my_rocks [query_source]=$query_source [encrypted]=$encrypted
    [suffix]=$suffix)
  step 'Start database nodes' each_node names mysql_start_node cluster
  case $setup_type in
    replication) step 'Configure replication' mysql_configure_replication cluster ;;
    gr) step 'Configure group replication' mysql_configure_group_replication cluster ;;
  esac
  if [[ $query_source == slowlog ]]; then
    step 'Enable the slow query log' each_node names mysql_enable_slowlog cluster
  fi
  if [[ $my_rocks == true ]]; then
    step 'Check MyRocks' each_node names mysql_check_myrocks
  fi
  if [[ $backup == true ]]; then
    step 'Start MinIO for backups' mysql_start_minio
  fi
  step 'Wait for PMM Server' wait_pmm_server_ready
  step 'Install PMM Client' each_node names install_pmm_client "$client" "$tarball"
  # One registration at a time: a freshly ready pmm-managed answers concurrent
  # ones with a bare 'Internal server error'.
  step 'Set up PMM agents' mysql_setup_agents cluster
  step 'Register MySQL with PMM' each_node names mysql_register cluster
  # On every node: tests write through whichever container
  # `docker ps` lists first, which can be a group-replication secondary.
  if [[ $engine == mariadb ]]; then
    step 'Clear read-only' each_node names mysql_sql 'SET GLOBAL read_only=OFF;'
  else
    step 'Clear read-only' each_node names mysql_sql 'SET GLOBAL super_read_only=OFF; SET GLOBAL read_only=OFF;'
  fi
  step 'Run workload' each_node targets mysql_workload "$engine"
  report_agent_status "${names[@]}"
}

# Usage: mysql_sql NODE SQL
mysql_sql() {
  docker exec -e "MYSQL_PWD=$MYSQL_ROOT_PASSWORD" "$1" mysql -uroot --batch --skip-column-names -e "$2" ||
    die "SQL failed on $1: ${2:0:80}"
}

# Usage: mysql_cleanup NAME_PREFIX -- the containers, companions and volumes of a previous run
mysql_cleanup() {
  local ids agent_ids volumes prefix=$1
  ids=$(docker ps -aq --filter "name=^$prefix") || die 'docker ps failed.'
  agent_ids=$(docker ps -a --filter label=pmm-qa.engine=pmm-agent --format '{{.ID}} {{.Label "pmm-qa.parent"}}') ||
    die 'docker ps failed.'
  ids+=${ids:+$'\n'}$(awk -v p="$prefix" 'index($2, p) == 1 { print $1 }' <<<"$agent_ids")
  if [[ -n $ids ]]; then
    # shellcheck disable=SC2086 # one id per word
    must docker rm -fv $ids >/dev/null
  fi
  volumes=$(docker volume ls -q --filter "name=^$prefix") || die 'docker volume ls failed.'
  if [[ -n $volumes ]]; then
    # shellcheck disable=SC2086 # one volume per word
    must docker volume rm -f $volumes >/dev/null
  fi
  ensure_pmm_network
}

# The first host port from 3306 with room for every node after it, so a
# second topology on the same host does not collide with the ports the first one published.
# Usage: mysql_first_free_port NODES
# Stdout: the base port
mysql_first_free_port() {
  local nodes=$1 published port=3306 offset taken
  published=$(docker ps --format '{{.Ports}}') || return 1
  while :; do
    taken=false
    for ((offset = 0; offset < nodes; offset++)); do
      if [[ $published == *":$((port + offset))->"* ]]; then
        taken=true
        break
      fi
    done
    if [[ $taken == false ]]; then
      break
    fi
    port=$((port + offset + 1))
  done
  printf '%s' "$port"
}

# Usage: mysql_start_node NODE CLUSTER
mysql_start_node() {
  local name=$1 node=${1##*_} entrypoint=false
  local -n c=$2
  # mysql:5.7 (EL7) has no systemd; its entrypoint takes the flags.
  if [[ ${c[engine]} == mysql && ${c[version]} == 5.7 ]]; then
    entrypoint=true
  fi
  # Root: tests `docker exec` without --user
  # and read pmm-agent's root-owned config. mysqld itself still runs as mysql.
  local -a run=(
    docker run --detach --name "$name" --hostname "$name" --user root
    --label "pmm-qa.engine=${c[engine]}" --label "pmm-qa.${c[engine]}.setup-type=${c[setup_type]:-single}"
    --network pmm-qa --env "MYSQL_ROOT_PASSWORD=$MYSQL_ROOT_PASSWORD"
    --volume "${name}_pmm:/usr/local/percona/pmm" --volume "${name}_tmp:/tmp"
  ) flags=(
    "--server-id=$node" "--report-host=$name" --bind-address=0.0.0.0 --max-connections=1000
    --innodb-buffer-pool-size=256M --innodb-monitor-enable=all --user=mysql
  )
  # /var/run is the systemd images' /run tmpfs, so their socket lives elsewhere.
  if [[ ${c[engine]} == mysql ]]; then
    mysql_socket_dir "$node"
    if [[ $entrypoint == true ]]; then
      run+=(--volume "/tmp/mysql-sockets/$node:/var/run/mysqld")
    else
      run+=(--volume "/tmp/mysql-sockets/$node:/var/lib/mysql-sockets")
      flags+=(--socket=/var/lib/mysql-sockets/mysqld.sock)
    fi
  fi
  # Node N on host port base+N-1, except PS 5.7, which has none.
  if [[ ${c[engine]} != ps || ${c[version]} != 5.7 ]]; then
    run+=(--publish "$((c[base_port] + node - 1)):3306")
  fi
  if [[ ${c[engine]} == ps ]]; then
    flags+=(--userstat=1)
  fi
  if [[ ${c[engine]} == mariadb ]]; then
    flags+=(--performance_schema=ON --performance_schema_consumer_events_statements_current=ON
      --log-error=/var/log/mysqld.log)
  fi
  # Native password auth is needed below 9.x; only 8.4 ships it off.
  if [[ ${c[version]} == 8.4 ]]; then
    flags+=(--mysql-native-password=ON)
  fi
  if [[ -n ${c[setup_type]} ]]; then
    mysql_replication_flags flags "$name" "$node" "$2"
  fi
  if [[ ${c[setup_type]} == gr ]]; then
    mysql_gr_flags flags "$name" "$2"
  fi
  if [[ $entrypoint == true ]]; then
    must "${run[@]}" "pmm-qa/mysql:5.7" "${flags[@]}" >/dev/null
  else
    must "${run[@]}" "${SYSTEMD_RUN[@]}" "pmm-qa/${c[engine]}:${c[version]}" >/dev/null
    mysql_systemd_start "$name" "${c[engine]}" "${c[my_rocks]}" "${flags[@]}"
  fi
  if ! (retry 60 "$name to accept MySQL connections" docker exec "$name" mysqladmin ping \
    --host=127.0.0.1 --protocol=tcp -uroot "-p$MYSQL_ROOT_PASSWORD" --silent >/dev/null); then
    docker exec "$name" tail -40 /var/log/mysqld.log >&2 || docker logs --tail 40 "$name" >&2 || true
    die "$name did not start."
  fi
}

# Root's password is set outside the binlog, so replicas and group members start without GTIDs.
# Usage: mysql_systemd_start NODE ENGINE MY_ROCKS FLAGS...
mysql_systemd_start() {
  local name=$1 my_rocks=$3 flag socket='' init='mysqld --initialize-insecure --user=mysql' unit=mysqld
  local -a cnf=('[mysqld]')
  if [[ $2 == mariadb ]]; then
    init='mariadb-install-db --user=mysql --skip-test-db' unit=mariadb
  fi
  shift 3
  for flag; do
    cnf+=("${flag#--}")
    if [[ $flag == --socket=* ]]; then
      socket=${flag#--socket=}
    fi
  done
  if [[ -n $socket ]]; then
    cnf+=('[client]' "socket=$socket")
  fi
  printf '%s\n' "${cnf[@]}" | docker exec -i "$name" sh -c 'cat >/etc/my.cnf.d/zz-pmm-qa.cnf' ||
    die "Writing the mysqld options of $name failed."
  if ! docker exec "$name" sh -ceu "$init; systemctl enable -q --now $unit" >/dev/null; then
    docker exec "$name" tail -40 /var/log/mysqld.log >&2 || true
    die "mysqld did not start on $name."
  fi
  retry 60 "root password on $name" docker exec "$name" mysql -uroot -e "SET SQL_LOG_BIN=0;
    ALTER USER 'root'@'localhost' IDENTIFIED BY '$MYSQL_ROOT_PASSWORD';
    CREATE USER IF NOT EXISTS 'root'@'%' IDENTIFIED BY '$MYSQL_ROOT_PASSWORD';
    GRANT ALL PRIVILEGES ON *.* TO 'root'@'%' WITH GRANT OPTION;" >/dev/null
  if [[ $my_rocks == true ]]; then
    must docker exec -e "MYSQL_PWD=$MYSQL_ROOT_PASSWORD" "$name" ps-admin --enable-rocksdb -uroot >/dev/null
  fi
}

# The host reaches node N's socket at /tmp/mysql-sockets/N/mysql.sock, which
# the CLI socket tests use.
# Usage: mysql_socket_dir NODE
mysql_socket_dir() {
  must docker run --rm --volume /tmp:/host-tmp "$BUSYBOX_IMAGE" sh -c "
      rm -rf /host-tmp/mysql-sockets/$1 && mkdir -p /host-tmp/mysql-sockets/$1 &&
      chmod 0777 /host-tmp/mysql-sockets/$1 && ln -s mysqld.sock /host-tmp/mysql-sockets/$1/mysql.sock"
}

# GTID and binlog flags every replicated topology needs.
# Usage: mysql_replication_flags FLAGS_ARRAY NAME NODE CLUSTER
mysql_replication_flags() {
  local -n repl_flags=$1 c=$4
  local name=$2 node=$3 setup_type=${c[setup_type]} version=${c[version]}
  repl_flags+=(
    --gtid-mode=ON --enforce-gtid-consistency=ON --log-bin=binlog --binlog-checksum=NONE
    "--relay-log=$name-relay-bin" --relay-log-recovery=ON --relay-log-purge=ON
    "--disabled-storage-engines=MyISAM,BLACKHOLE,FEDERATED,ARCHIVE,MEMORY"
  )
  if [[ $setup_type == replication ]]; then
    repl_flags+=(--sync-binlog=1)
  fi
  if [[ $setup_type == replication && $node -gt 1 && $version != 5.7 ]]; then
    repl_flags+=(--replica-parallel-workers=4 --replica-preserve-commit-order=ON)
  fi
  # replica_parallel_type is removed in MySQL 9.5.
  if [[ $setup_type == replication && $node -gt 1 && $version == 8.* ]]; then
    repl_flags+=(--replica-parallel-type=LOGICAL_CLOCK)
  fi
  if [[ $version == 5.7 ]]; then
    repl_flags+=(--log-slave-updates=ON)
  else
    repl_flags+=(--log-replica-updates=ON)
  fi
}

# Usage: mysql_gr_flags FLAGS_ARRAY NAME CLUSTER
mysql_gr_flags() {
  local -n gr_flags=$1 c=$3
  local name=$2 seed seeds=''
  for seed in ${c[names]}; do
    seeds+=${seeds:+,}$seed:34061
  done
  if [[ ${c[version]} == 5.7 ]]; then
    gr_flags+=(
      --binlog-format=ROW --master-info-repository=TABLE --relay-log-info-repository=TABLE
      --transaction-write-set-extraction=XXHASH64
    )
  else
    gr_flags+=(--loose-group-replication-recovery-get-public-key=ON)
  fi
  gr_flags+=(
    --plugin-load-add=group_replication.so
    --loose-group-replication-group-name=aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee
    "--loose-group-replication-local-address=$name:34061"
    "--loose-group-replication-group-seeds=$seeds"
    --loose-group-replication-communication-stack=XCOM
    --loose-group-replication-start-on-boot=OFF
    --loose-group-replication-bootstrap-group=OFF
    --loose-group-replication-single-primary-mode=ON
    --loose-group-replication-enforce-update-everywhere-checks=OFF
    --loose-group-replication-recovery-retry-count=10
    --loose-group-replication-recovery-reconnect-interval=60
  )
}

# Usage: mysql_replica_running NODE VERSION
mysql_replica_running() {
  local status field=Replica statement='SHOW REPLICA STATUS'
  if [[ $2 == 5.7 ]]; then
    field=Slave statement='SHOW SLAVE STATUS'
  fi
  status=$(docker exec -e "MYSQL_PWD=$MYSQL_ROOT_PASSWORD" "$1" mysql -uroot --vertical -e "$statement") || return 1
  [[ $status == *"${field}_IO_Running: Yes"* && $status == *"${field}_SQL_Running: Yes"* ]]
}

# Usage: mysql_start_replica NODE CLUSTER
mysql_start_replica() {
  local -n c=$2
  local -a names
  read -ra names <<<"${c[names]}"
  if [[ ${c[version]} == 5.7 ]]; then
    mysql_sql "$1" "CHANGE MASTER TO MASTER_HOST='${names[0]}', MASTER_PORT=3306,
      MASTER_USER='repl_user', MASTER_PASSWORD='$MYSQL_ROOT_PASSWORD', MASTER_AUTO_POSITION=1; START SLAVE;"
  else
    mysql_sql "$1" "CHANGE REPLICATION SOURCE TO SOURCE_HOST='${names[0]}', SOURCE_PORT=3306,
      SOURCE_USER='repl_user', SOURCE_PASSWORD='$MYSQL_ROOT_PASSWORD', SOURCE_AUTO_POSITION=1,
      GET_SOURCE_PUBLIC_KEY=1; START REPLICA;"
  fi
  retry 60 "$1 replication threads" mysql_replica_running "$1" "${c[version]}" >/dev/null
}

# Usage: mysql_configure_replication CLUSTER
mysql_configure_replication() {
  local -n c=$1
  local -a names replicas
  read -ra names <<<"${c[names]}"
  replicas=("${names[@]:1}")
  mysql_sql "${names[0]}" "CREATE USER IF NOT EXISTS 'repl_user'@'%' IDENTIFIED BY '$MYSQL_ROOT_PASSWORD';
    GRANT REPLICATION SLAVE ON *.* TO 'repl_user'@'%';"
  each_node replicas mysql_start_replica "$1"
  mysql_seed_testdb "$1"
}

# A member carrying GTIDs the group lacks is refused (ERROR 3092), and the
# mysql:5.7 entrypoint logs its first-boot user setup, so each member starts clean.
# Usage: mysql_prepare_gr_member NODE VERSION
mysql_prepare_gr_member() {
  local version=$2 grants reset='RESET MASTER;'
  # 8.4 removed RESET MASTER; its replacement only arrived in 8.2.
  if [[ $version != 5.7 && $version != 8.0 ]]; then
    reset='RESET BINARY LOGS AND GTIDS;'
  fi
  if [[ $version == 5.7 ]]; then
    grants="GRANT REPLICATION SLAVE ON *.* TO 'repl_user'@'%';
      CHANGE MASTER TO MASTER_USER='repl_user', MASTER_PASSWORD='$MYSQL_ROOT_PASSWORD'
        FOR CHANNEL 'group_replication_recovery';"
  else
    grants="GRANT REPLICATION SLAVE, CONNECTION_ADMIN, BACKUP_ADMIN, GROUP_REPLICATION_STREAM,
        SERVICE_CONNECTION_ADMIN, SYSTEM_VARIABLES_ADMIN ON *.* TO 'repl_user'@'%';
      CHANGE REPLICATION SOURCE TO SOURCE_USER='repl_user', SOURCE_PASSWORD='$MYSQL_ROOT_PASSWORD'
        FOR CHANNEL 'group_replication_recovery';"
  fi
  mysql_sql "$1" "$reset SET SQL_LOG_BIN=0;
    CREATE USER IF NOT EXISTS 'repl_user'@'%' IDENTIFIED BY '$MYSQL_ROOT_PASSWORD';
    $grants
    SET SQL_LOG_BIN=1;"
}

# Usage: mysql_gr_online PRIMARY MEMBERS
mysql_gr_online() {
  [[ $(mysql_sql "$1" "SELECT COUNT(*) FROM performance_schema.replication_group_members
    WHERE MEMBER_STATE='ONLINE';") == "$2" ]]
}

# Usage: mysql_configure_group_replication CLUSTER
mysql_configure_group_replication() {
  local -n c=$1
  local -a names members
  read -ra names <<<"${c[names]}"
  members=("${names[@]:1}")
  each_node names mysql_prepare_gr_member "${c[version]}"
  mysql_sql "${names[0]}" 'SET GLOBAL group_replication_bootstrap_group=ON;
    START GROUP_REPLICATION; SET GLOBAL group_replication_bootstrap_group=OFF;'
  each_node members mysql_sql 'START GROUP_REPLICATION;'
  retry 120 "${#names[@]} online GR members" mysql_gr_online "${names[0]}" "${#names[@]}" >/dev/null
  mysql_seed_testdb "$1"
}

mysql_has_test_row() {
  [[ $(mysql_sql "$1" 'SELECT COUNT(*) FROM testdb.testdb WHERE id=1;') == 1 ]]
}

mysql_wait_test_row() {
  retry 60 "test row on $1" mysql_has_test_row "$1" >/dev/null
}

# Usage: mysql_seed_testdb CLUSTER
mysql_seed_testdb() {
  local -n c=$1
  local -a names replicas
  read -ra names <<<"${c[names]}"
  replicas=("${names[@]:1}")
  mysql_sql "${names[0]}" "CREATE DATABASE IF NOT EXISTS testdb;
    CREATE TABLE IF NOT EXISTS testdb.testdb (id INT PRIMARY KEY, data VARCHAR(100));
    INSERT INTO testdb.testdb VALUES (1, 'Initial data from node mysql1')
      ON DUPLICATE KEY UPDATE data=VALUES(data);"
  each_node replicas mysql_wait_test_row
}

# Usage: mysql_enable_slowlog NODE CLUSTER
mysql_enable_slowlog() {
  local -n c=$2
  local replica_statements=log_slow_replica_statements rate_limit=''
  if [[ ${c[version]} == 5.7 || ${c[engine]} == mariadb ]]; then
    replica_statements=log_slow_slave_statements
  fi
  # log_slow_rate_limit is a Percona Server variable.
  if [[ ${c[engine]} == ps ]]; then
    rate_limit='SET GLOBAL log_slow_rate_limit=1;'
  fi
  mysql_sql "$1" "SET GLOBAL slow_query_log=ON; SET GLOBAL long_query_time=0; $rate_limit
    SET GLOBAL log_slow_admin_statements=ON; SET GLOBAL $replica_statements=ON;"
}

mysql_check_myrocks() {
  [[ $(mysql_sql "$1" "SELECT COUNT(*) FROM information_schema.engines
    WHERE engine='ROCKSDB' AND support IN ('YES', 'DEFAULT');") == 1 ]] ||
    die "MyRocks is not enabled on $1."
}

# The container, volume, ports and bucket the backup tests expect.
mysql_start_minio() {
  docker rm -fv minio >/dev/null 2>&1 || true
  docker volume rm -f minio_backups >/dev/null 2>&1 || true
  must docker run --detach --name minio --network pmm-qa --volume minio_backups:/backups \
    --publish 9010:9000 --publish 9001:9001 \
    --env MINIO_ROOT_USER=minio1234 --env MINIO_ROOT_PASSWORD=minio1234 \
    pgsty/minio:RELEASE.2026-08-04T00-00-00Z server /backups --address 0.0.0.0:9000 --console-address 0.0.0.0:9001 >/dev/null
  retry 60 MinIO docker exec minio mc alias set myminio http://127.0.0.1:9000 minio1234 minio1234 >/dev/null
  must docker exec minio mc mb --ignore-existing myminio/bcp >/dev/null
}

# Usage: mysql_setup_agents CLUSTER
mysql_setup_agents() {
  local -n c=$1
  local name agent
  local -a names
  read -ra names <<<"${c[names]}"
  for name in "${names[@]}"; do
    if [[ $NOMAD != true ]]; then
      setup_pmm_agent "$name" "${c[encrypted]}" /tmp/pmm-agent.log "$name${SHARD_NAME:+-$SHARD_NAME}"
      continue
    fi
    # Tests find the database container by grepping container names for ps,
    # ps_pmm or mysql_pmm, so the companion's name must contain none of them.
    agent=nomad_agent_$(cksum <<<"$name" | cut -d' ' -f1)
    must docker run --detach --name "$agent" --user root \
      --label pmm-qa.engine=pmm-agent --label "pmm-qa.parent=$name" \
      --network "container:$name" --pid "container:$name" --volumes-from "$name" \
      "${NOMAD_CGROUPS[@]}" --entrypoint sleep "pmm-qa/${c[engine]}:${c[version]}" infinity >/dev/null
    must docker exec --user root "$agent" sh -c \
      'ln -sf /usr/local/percona/pmm/bin/pmm-admin /usr/local/bin/pmm-admin
       ln -sf /usr/local/percona/pmm/bin/pmm-agent /usr/local/bin/pmm-agent'
    setup_pmm_agent "$name" "${c[encrypted]}" /tmp/pmm-agent.log "$name${SHARD_NAME:+-$SHARD_NAME}" "$agent"
  done
  each_node names wait_pmm_agent
}

# Usage: mysql_register NODE CLUSTER
mysql_register() {
  local -n c=$2
  local engine=${c[engine]}
  local -a add=(pmm-admin add mysql "--query-source=${c[query_source]}" --username=root "--password=$MYSQL_ROOT_PASSWORD")
  case ${c[setup_type]} in
    gr)
      add+=("--environment=$engine-gr-dev" "--cluster=$engine-gr-dev-cluster")
      add+=("--replication-set=$engine-gr-replication")
      ;;
    replication)
      add+=("--environment=$engine-replication-dev" "--cluster=$engine-replication-dev-cluster")
      add+=("--replication-set=$engine-async-replication")
      ;;
    *) add+=("--environment=$engine-dev" "--cluster=$engine-single-dev-cluster") ;;
  esac
  pmm_register "$1" "${add[@]}" --debug "${1}_${c[suffix]}" 127.0.0.1:3306
  wait_exporters "$1" /tmp/pmm-agent.log mysqld_exporter
}

# sysbench runs detached, so the setup does not wait out its run (30 s for PS,
# 60 s for MySQL and MariaDB); the rc check at the end only catches a
# workload that already failed.
# Usage: mysql_workload NODE ENGINE
mysql_workload() {
  local seconds=30
  if [[ $2 != ps ]]; then
    seconds=60
  fi
  local sysbench='sysbench /usr/share/sysbench/oltp_read_write.lua --mysql-host=127.0.0.1
    --mysql-port=3306 --mysql-user=sbtest --mysql-password=password --mysql-db=sbtest
    --tables=10 --table-size=100000'
  mysql_sql "$1" "CREATE DATABASE IF NOT EXISTS sbtest;
    CREATE USER IF NOT EXISTS 'sbtest'@'localhost' IDENTIFIED BY 'password';
    GRANT ALL PRIVILEGES ON *.* TO 'sbtest'@'localhost';
    CREATE USER IF NOT EXISTS 'sbtest'@'127.0.0.1' IDENTIFIED BY 'password';
    GRANT ALL PRIVILEGES ON *.* TO 'sbtest'@'127.0.0.1';
    FLUSH PRIVILEGES;"
  must docker exec "$1" sh -c 'echo running > /tmp/workload.rc'
  must docker exec --detach "$1" sh -c "{ ${sysbench//$'\n'/ } --threads=10 prepare &&
    ${sysbench//$'\n'/ } --threads=16 --time=$seconds run; } > /tmp/workload.log 2>&1
    echo \$? > /tmp/workload.rc"
  mysql_sql "$1" 'CREATE DATABASE IF NOT EXISTS school;'
  docker exec -i -e "MYSQL_PWD=$MYSQL_ROOT_PASSWORD" "$1" mysql -uroot school <"$FRAMEWORK_DIR/images/mysql/load.sql" >/dev/null ||
    die "Loading the school schema into $1 failed."
  # shellcheck disable=SC2016 # expanded by the container's shell
  must docker exec "$1" sh -c 'rc=$(cat /tmp/workload.rc)
    [ "$rc" = running ] || [ "$rc" = 0 ] || { tail -20 /tmp/workload.log; exit 1; }'
}

# mysql_ssl_VERSION with users pmm/pmm and X509-only pmm_tls, registered over TLS with mysqld's own
# certificates, which tests read from tls-ssl-setup/mysql/VERSION/ on the host.
setup_ssl_mysql() {
  local version client tarball='' container suffix=$((RANDOM % 10000))
  version=$(resolved_version MS_VERSION SSL_MYSQL "$DB_VERSION")
  client=$(resolved_client_version SSL_MYSQL DB_CONFIG)
  container=mysql_ssl_$version
  step "Prepare image pmm-qa/ps:$version" ensure_image ps "$version"
  tarball=$(fetch_client_tarball "$client") || die "Could not fetch $client."
  step 'Start mysqld' ssl_mysql_start "$container" "$version"
  attach_pmm_client "$container" "$client" "$tarball" /pmm-agent.log
  pmm_register "$container" pmm-admin add mysql --username=pmm --password=pmm --query-source=perfschema --tls \
    --tls-skip-verify --tls-ca=/var/lib/mysql/ca.pem --tls-cert=/var/lib/mysql/client-cert.pem \
    --tls-key=/var/lib/mysql/client-key.pem "${container}_ssl_service_$suffix"
  wait_exporters "$container" /pmm-agent.log mysqld_exporter
  step 'Copy the client certificates' copy_out "$container" /var/lib/mysql \
    "$PMM_QA_ROOT/tls-ssl-setup/mysql/$version" ca.pem client-key.pem client-cert.pem
  report_agent_status "$container"
}

# Usage: ssl_mysql_start CONTAINER VERSION
ssl_mysql_start() {
  local container=$1 version=$2
  local -a args=(
    --server-id=1 --bind-address=0.0.0.0 --require-secure-transport=ON --user=mysql
    --innodb-buffer-pool-size=256M --innodb-buffer-pool-instances=1 --innodb-flush-method=O_DIRECT
    --innodb-numa-interleave=1 --innodb-flush-neighbors=0 --innodb-monitor-enable=all --userstat=1
    --log-bin --log-output=file --slow-query-log=ON --long-query-time=0 --log-slow-rate-limit=1
    --log-slow-rate-type=query --log-slow-verbosity=full --log-slow-admin-statements=ON
    --slow-query-log-always-write-time=1 --slow-query-log-use-global-control=all
  )
  case $version in
    5.7) args+=(--innodb-log-file-size=1G --expire-logs-days=1 --log-slow-slave-statements=ON) ;;
    8.0) args+=(--innodb-log-file-size=1G --binlog-expire-logs-seconds=600 --log-slow-slave-statements=ON) ;;
    8.4) args+=(--innodb-log-file-size=1G --binlog-expire-logs-seconds=600 --log-slow-replica-statements=ON) ;;
    *) args+=(--innodb-redo-log-capacity=1G --binlog-expire-logs-seconds=600 --log-slow-replica-statements=ON) ;;
  esac
  fresh_containers "$container"
  docker network rm "${container}_network" >/dev/null 2>&1 || true
  must docker network create "${container}_network" >/dev/null
  must docker run --detach --name "$container" --hostname "$container" --user root --label pmm-qa.engine=ssl_mysql \
    --network "${container}_network" "${SYSTEMD_RUN[@]}" "pmm-qa/ps:$version" >/dev/null
  must docker network connect pmm-qa "$container"
  mysql_systemd_start "$container" ps false "${args[@]}"
  ssl_mysql_wait "$container"
  mysql_sql "$container" "CREATE USER pmm@'%' IDENTIFIED BY 'pmm'; GRANT ALL ON *.* TO pmm@'%'; CREATE USER 'pmm_tls'@'%' REQUIRE X509;"
}

# Usage: ssl_mysql_wait CONTAINER
ssl_mysql_wait() {
  retry 180 "$1 to accept MySQL connections" docker exec "$1" mysqladmin ping \
    --host=127.0.0.1 --protocol=tcp -uroot "-p$MYSQL_ROOT_PASSWORD" --silent >/dev/null
}
