# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15153](https://perconadev.atlassian.net/browse/PMM-15153): Fixed an issue where the **Service Summary** panel on the [PostgreSQL Instance Summary](../reference/dashboards/dashboard-postgresql-instance-summary.md) dashboard showed **all available agents are outdated** for Amazon RDS and Azure Database services, although no agent was outdated. The summary now runs on the agent that monitors the service: the one built into PMM Server by default, or the PMM Client configured to monitor the service. The MySQL summary is still not available for remote services, including Amazon RDS and Azure. For these services, the **Service Summary** panel on the [MySQL Instance Summary](../reference/dashboards/dashboard-mysql-instance-summary.md) dashboard now says so instead of reporting outdated agents.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
