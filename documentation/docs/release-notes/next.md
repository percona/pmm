# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

## ✅ Fixed issues

- [PMM-9884](https://perconadev.atlassian.net/browse/PMM-9884): Fixed an issue where the **Service Summary** panel on the [MySQL](../reference/dashboards/dashboard-mysql-instance-summary.md), [MongoDB](../reference/dashboards/dashboard-mongodb-instance-summary.md) and [PostgreSQL](../reference/dashboards/dashboard-postgresql-instance-summary.md) Instance Summary dashboards kept showing the previous service's report after you picked another **Service Name**, until you refreshed the dashboard. The panel now follows the selected service, including a service that was removed and added again under the same name.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
