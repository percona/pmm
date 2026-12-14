# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-15500](https://perconadev.atlassian.net/browse/PMM-15500): The **Top 10 CPU Intensive Queries**, **Top 10 Memory Intensive Queries**, **Top 10 Queries by I/O Wait** and **Top 10 Queries by Shared Block Reads** tables on the [PostgreSQL Top Queries](../reference/dashboards/dashboard-postgresql-topqueries.md) dashboard now fit every column on screen. Per-query averages and execution counts were previously cut off or hidden, even on wide screens.

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
