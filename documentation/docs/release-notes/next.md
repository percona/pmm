# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-15878](https://perconadev.atlassian.net/browse/PMM-15878): The **Clusters** tab on **MongoDB > Operations > Fleet** is redesigned. A **Fleet health** card shows how many clusters are healthy, and **Show unhealthy clusters** filters the list to the rest. An **Alerts** card shows the alerts firing on cluster members, or how many MongoDB alert rules watch the clusters. An **Events** card counts what happened to the clusters in the last 7 days, such as MongoDB installs, failed scans and mongod restarts, and shows how many members are failing scans now or waiting for a restart after an upgrade. Search and the **Health**, **Type**, **Environment** and new **Version** filters sit in one bar, and each filter option shows how many clusters it matches. You can group clusters by health status, environment, type or version. Each cluster's health now says why, for example which member is down, the member count turns red while a member is down, and a clock marks a cluster with a member not observed for more than 5 minutes. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-fleet-health).
- [PMM-15879](https://perconadev.atlassian.net/browse/PMM-15879): Each cluster on **MongoDB > Operations > Fleet** now opens a cluster details page. It shows the cluster's health and members with their database and infrastructure metrics, the key replica set readings at a glance, firing alerts, failed advisor checks and recent events, the last 7 days of oplog window and replication lag, and the last hour's workload and read routing. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-cluster-details).
- [PMM-16062](https://perconadev.atlassian.net/browse/PMM-16062): The cluster details page on **MongoDB > Operations** now covers sharded clusters. Their members are grouped by router, config server and shard, with each shard's size and members that are down. The page shows the lowest oplog headroom and free disk with the shard that has them, the highest read and write latency, the majority commit lag, and the busiest router's connections. A **Shard balance** section compares each shard's share of the data with its share of writes and reads, and flags a hot shard. A **Workload** section charts reads, writes and write latency through the routers, and names the query with the most load. Each shard and the config servers also open on a page of their own. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-cluster-details).

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
