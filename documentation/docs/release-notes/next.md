# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-16194](https://perconadev.atlassian.net/browse/PMM-16194): Fixed an issue where PMM Client memory grew until a restart when `mongod` ran with `systemLog.quiet` and Query Analytics read its [log file](../install-pmm/install-pmm-client/connect-database/mongodb.md#step-2-configure-query-source-for-mongodb-query-analytics) (`mongolog`). Memory usage now stays bounded. With `systemLog.quiet` set, PMM Client logs a warning at startup, because the user can be missing from queries of connections that stay idle for a long time.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
