# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-15796](https://perconadev.atlassian.net/browse/PMM-15796): **MongoDB > Operations** now checks every precondition it can before an install starts, and reports every problem at once instead of one at a time. The **Nodes** page and the install form block a node whose scans are failing, whose last scan couldn't reach Percona's repository, or that has no package manager. The install form refuses a replica set name already used in the same environment and cluster, and nodes that run different Linux distributions. With the default data path, it blocks a node whose last scan found less than 5 GiB free. Before the install changes anything on the nodes, its pre-check also makes sure that every node resolves the name of every member and, on Ubuntu, that `curl` is installed. **Install MongoDB** on the **Automations** page now opens the **Nodes** page filtered to **Ready to install**. For details, see [Operations for MongoDB](../use/mongodb-operations.md#check-your-nodes).

## ✅ Fixed issues

## 🔶 Known issues

## ⚠️ Breaking changes {% raw %}{#breaking-changes}{% endraw %}

### 🗓️ Plan ahead

PMM 3.15.0 removes PostgreSQL 14 from PMM Server, which [PMM 3.11.0 deprecated](3.11.0.md#postgresql-14-deprecated-in-pmm-server). Check whether this affects you, so you can prepare before you upgrade to it:

| What's removed | What to do |
|----------------|------------|
| PostgreSQL 14 in PMM Server. External PostgreSQL needs version 15 or later. | [Upgrade from PMM 3.9.1 or earlier](../pmm-upgrade/prepare_postgresql_14_removal.md) and [check your external PostgreSQL version](../pmm-upgrade/prepare_postgresql_14_removal.md#external-database) before 3.15.0 |

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
