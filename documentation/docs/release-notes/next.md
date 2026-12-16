# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15999](https://perconadev.atlassian.net/browse/PMM-15999): Fixed an issue where **Disk IO Utilization** could show values above 100%, for example 722%, on a busy disk at short time ranges. This happened when a late metric sample counted several seconds of disk busy time in one short interval. Disk IO Utilization now stays between 0% and 100% in [Node Summary](../reference/dashboards/dashboard-node-summary.md), [Disk Details](../reference/dashboards/dashboard-disk-details.md), [Nodes Compare](../reference/dashboards/dashboard-nodes-compare.md), [MongoDB ReplSet Summary](../reference/dashboards/dashboard-mongodb-replset-summary.md) and [MongoDB Router Summary](../reference/dashboards/dashboard-mongodb-router-summary.md).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
