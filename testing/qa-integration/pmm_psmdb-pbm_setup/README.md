# PSMDB with PBM

Compose stacks for the `PSMDB` setup of
[pmm-framework](../pmm_qa/pmm-framework/README.md). Run them through it, not
by hand: it builds the images, starts the stack and registers every member
with PMM.

- `docker-compose-rs.yaml`: a replica set (rs101-rs103), plus a second one
  (rs201-rs203) with `COMPOSE_PROFILES=extra`, the Kerberos KDC, MinIO and the
  PBM agents. With `MONGOT=true` (PSMDB 8.3+), the framework mounts
  `conf/mongod-rs-mongot` and runs `mongot1`-`mongot3` from `conf/mongot`, one
  in each data-bearing member's network namespace, registered as external
  services with the member's labels.
- `docker-compose-sharded.yaml`: two shards, a config replica set, `mongos`
  and the `chunk-churn` service that keeps chunks moving.
- `docker-compose-pmm.yaml`: a PMM Server on 443, for
  `qa-psmdb-pbm-full.yml`.
- `conf/`: the mongod, mongos, PBM and datagen config the containers mount;
  `keyfile` and `conf/sysconfig`, `conf/krb`, `conf/mongos/mongos.service` are
  baked into the `psmdb` image, which builds with this folder as its context.
- `generate_opcountersrepl_traffic.sh`: replication traffic for the sharded
  cluster, run by the framework after setup.
- `generate_shard_write_traffic.sh`: a load that lands on one shard
  (`TARGET_SHARD=rs1` or `rs2`), for the per-shard panels of MongoDB Sharded
  Cluster Summary: writes by `_id` (`LOAD=write`), or unindexed queries that
  examine many documents per one returned (`LOAD=scan`). The framework runs it
  for `HOT_SHARD` and `SCAN_SHARD` on a sharding setup; a test can also run it
  from this folder.

The tests for this stack are in [`psmdb_pbm_auth`](../../psmdb_pbm_auth/README.md).
