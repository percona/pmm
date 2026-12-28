#!/usr/bin/env bats
# shellcheck disable=SC2329,SC2317  # stubs below are invoked indirectly by preflight_database_setups.

load helpers/test_helper

# preflight_database_setups() calls out to resolve_pmm_server and
# require_command; stub them so these tests exercise only the
# parallel/sequential conflict decision.
setup() {
  reset_framework_state
  resolve_pmm_server() { :; }
  require_command() { :; }
  WARNINGS=''
  log_warn() { WARNINGS+="$*"$'\n'; }
}

parallel_decision() {
  DATABASE_SPECS=("$@")
  PARALLEL=true
  preflight_database_setups
  printf '%s' "$PARALLEL"
}

# The host-conflict cases die() rather than downgrade, so they need `run`.
preflight_run() {
  DATABASE_SPECS=("$@")
  PARALLEL=true
  run preflight_database_setups
}

@test "PS with MySQL, or two PS setups, fall back to sequential" {
  DATABASE_SPECS=(ps mysql)
  PARALLEL=true
  preflight_database_setups
  [[ $PARALLEL == false ]]
  [[ $WARNINGS == *'PS and MYSQL setups (both publish host ports from 3306)'* ]]
  [[ $(parallel_decision mysql ps) == false ]]
  [[ $(parallel_decision 'ps,SETUP_TYPE=replication' 'ps,SETUP_TYPE=gr') == false ]]
  [[ $(parallel_decision mariadb ps) == false && $(parallel_decision mysql mariadb) == false ]]
  [[ $(parallel_decision mariadb psmdb) == true ]]
}

@test "PSMDB and SSL PSMDB run in parallel" {
  [[ $(parallel_decision psmdb ssl_psmdb) == true ]]
}

@test "PSMDB replica-set and sharded cannot share a host" {
  for specs in 'psmdb psmdb,SETUP_TYPE=sharding' 'psmdb,SETUP_TYPE=sharding psmdb'; do
    # shellcheck disable=SC2086  # each half of $specs is one --database spec.
    preflight_run $specs
    [[ $status -eq 1 ]]
    [[ $output == *'two PSMDB setups'* ]]
    [[ $output == *'rs101..rs203 and host port 27027'* ]]
    [[ $output == *'separate machines'* ]]
  done
}

@test "two PSMDB setups of the same class cannot share a host" {
  preflight_run psmdb psmdb
  [[ $status -eq 1 ]]
  [[ $output == *'two PSMDB setups'* ]]

  preflight_run 'psmdb,SETUP_TYPE=pss' 'psmdb,SETUP_TYPE=psa'
  [[ $status -eq 1 ]]
  [[ $output == *'two PSMDB setups'* ]]

  preflight_run 'psmdb,SETUP_TYPE=sharding' 'psmdb,SETUP_TYPE=shards'
  [[ $status -eq 1 ]]
  [[ $output == *'two PSMDB setups'* ]]
}

@test "a standalone_no_pbm PSMDB shares a host and a run with a replica set or sharded cluster" {
  for other in psmdb 'psmdb,SETUP_TYPE=psa' 'psmdb,SETUP_TYPE=sharding'; do
    [[ $(parallel_decision "$other" 'psmdb,SETUP_TYPE=standalone_no_pbm') == true ]]
    [[ $(parallel_decision 'psmdb,SETUP_TYPE=standalone_no_pbm' "$other") == true ]]
  done
}

@test "two standalone_no_pbm PSMDB setups cannot share a host" {
  preflight_run 'psmdb,SETUP_TYPE=standalone_no_pbm' psmdb 'psmdb,SETUP_TYPE=Standalone_No_PBM'
  [[ $status -eq 1 ]]
  [[ $output == *'two standalone_no_pbm PSMDB setups (both pin container name psmdb-standalone)'* ]]
  [[ $output == *'separate machines'* ]]
}

@test "a PSMDB host conflict is caught behind an unrelated spec" {
  preflight_run ps psmdb valkey 'psmdb,SETUP_TYPE=sharding'
  [[ $status -eq 1 ]]
  [[ $output == *'two PSMDB setups'* ]]
}

@test "two SSL PSMDB setups fall back to sequential" {
  [[ $(parallel_decision ssl_psmdb ssl_psmdb) == false ]]
}

@test "EXTERNAL and VALKEY cannot share a host" {
  for specs in 'external valkey' 'valkey external'; do
    # shellcheck disable=SC2086  # each half of $specs is one --database spec.
    preflight_run $specs
    [[ $status -eq 1 ]]
    [[ $output == *'EXTERNAL and VALKEY setups'* ]]
    [[ $output == *'host port 6379'* ]]
    [[ $output == *'separate machines'* ]]
  done
}

@test "PDPGSQL patroni and PGSQL replication cannot share a host" {
  preflight_run 'pdpgsql,SETUP_TYPE=patroni' 'pgsql,SETUP_TYPE=replication'
  [[ $status -eq 1 ]]
  [[ $output == *'both publish host port 6432'* ]]
}

@test "single-node PDPGSQL and PGSQL replication run in parallel" {
  [[ $(parallel_decision pdpgsql 'pgsql,SETUP_TYPE=replication') == true ]]
}

@test "PCSM runs in parallel with PSMDB, and two PCSM setups fall back to sequential" {
  [[ $(parallel_decision 'psmdb,SETUP_TYPE=pss' pcsm) == true ]]
  DATABASE_SPECS=(pcsm 'pcsm,INSTANCES=1')
  PARALLEL=true
  preflight_database_setups
  [[ $PARALLEL == false ]]
  [[ $WARNINGS == *'two PCSM setups cannot run in parallel'* ]]
}

@test "PCSM SOURCE=psmdb runs after the PSMDB replica set it syncs, and is refused before one or with a sharded one" {
  DATABASE_SPECS=('psmdb,SETUP_TYPE=pss' 'pcsm,SOURCE=psmdb')
  PARALLEL=true
  preflight_database_setups
  [[ $PARALLEL == false ]]
  [[ $WARNINGS == *'PSMDB and PCSM SOURCE=psmdb setups (PCSM syncs from the PSMDB replica set) cannot run in parallel'* ]]
  [[ $(parallel_decision 'pcsm,SOURCE=psmdb' pgsql) == true ]]
  preflight_run 'pcsm,SOURCE=psmdb' 'psmdb,SETUP_TYPE=pss'
  [[ $status -ne 0 && $output == *'List --database psmdb before --database pcsm,SOURCE=psmdb: PCSM syncs from its replica set.'* ]]
  preflight_run 'psmdb,SETUP_TYPE=sharding' 'pcsm,SOURCE=psmdb'
  [[ $status -ne 0 && $output == *'PCSM SOURCE=psmdb needs a PSMDB replica set (SETUP_TYPE=pss or psa).'* ]]
  preflight_run pcsm 'pcsm,SOURCE=psmdb' 'psmdb,SETUP_TYPE=pss'
  [[ $status -ne 0 && $output == *'List --database psmdb before --database pcsm,SOURCE=psmdb: PCSM syncs from its replica set.'* ]]
}

@test "EXTERNAL and VALKEY each parallelize with other setups" {
  [[ $(parallel_decision external haproxy pdpgsql) == true ]]
  [[ $(parallel_decision valkey haproxy pdpgsql) == true ]]
}

# The five shards of qa-nightly-e2e-tests-matrix.yml, verbatim.
@test "every nightly setup shard provisions in parallel" {
  [[ $(parallel_decision mysql 'psmdb,SETUP_TYPE=pss' pgsql) == true ]]
  [[ $(parallel_decision 'ps,SETUP_TYPE=gr' pxc valkey) == true ]]
  [[ $(parallel_decision 'ps,SETUP_TYPE=replication' 'psmdb,SETUP_TYPE=sharding') == true ]]
  [[ $(parallel_decision 'ps,QUERY_SOURCE=slowlog,MY_ROCKS=true' 'pdpgsql,SETUP_TYPE=patroni' external) == true ]]
  [[ $(parallel_decision pxc pdpgsql haproxy) == true ]]
}


@test "a bare failing command fails a sequential setup, as it does in parallel" {
  # A fresh shell set up like the entrypoint: bats' own `run` already ignores
  # errexit for everything it calls.
  run bash -c '
    set -euo pipefail
    shopt -s inherit_errexit
    BATS_TEST_FILENAME=$1/tests/preflight.bats
    source "$1/tests/helpers/test_helper.bash"
    resolve_pmm_server() { :; }
    require_command() { :; }
    setup_haproxy() {
      false
      echo "ran past the failure"
    }
    DATABASE_SPECS=(haproxy)
    PARALLEL=false
    SETUP_RETRIES=0
    run_database_setups' _ "$FRAMEWORK_DIR"
  [[ $status -ne 0 ]]
  [[ $output != *'ran past the failure'* ]]
  [[ $output == *'haproxy failed after 1 attempt(s)'* ]]
}
