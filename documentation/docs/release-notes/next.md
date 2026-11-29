# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source database monitoring, management, and observability solution for MySQL, PostgreSQL, MongoDB, Valkey and Redis. PMM empowers you to:

- monitor the health and performance of your database systems
- identify patterns and trends in database behavior
- diagnose and resolve issues faster with actionable insights
- manage databases across on-premises, cloud, and hybrid environments

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-12362](https://perconadev.atlassian.net/browse/PMM-12362): Fixed an issue where the `pmm-agent` service that the RPM and DEB packages install ran as `root`. The service now runs as the `pmm-agent` system user, and on RPM-based systems the login shell of that user is `/sbin/nologin`. After you upgrade PMM Client, Query Analytics from the MySQL slow query log, MongoDB monitoring over a Unix socket, and the MongoDB `mongolog` query source stop until you give the service access. MySQL backup and restore, MongoDB physical restore, and MongoDB Operations need the service to run as `root`. For the steps, see [PMM Client service user and permissions](../install-pmm/install-pmm-client/service-permissions.md).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
