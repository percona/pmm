# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.
- [PMM-15902](https://perconadev.atlassian.net/browse/PMM-15902): Fixed an issue where Query Analytics (QAN) showed no MongoDB queries for a database until you restarted the QAN MongoDB profiler agent. This happened when the database existed on a member before any of its queries were profiled there. A common case is a secondary that becomes primary after a failover. PMM now collects these queries as soon as the [MongoDB profiler](../install-pmm/install-pmm-client/connect-database/mongodb.md#step-2-configure-query-source-for-mongodb-query-analytics) records them.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
