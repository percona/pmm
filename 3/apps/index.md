> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Database management apps

Tech Preview

These apps are not production-ready. Use them for testing and feedback only.

PMM Apps extend PMM with database management capabilities. They enable you to run and track operations on your database hosts directly from PMM, without SSH access.

## Available apps

- [MySQL Backups](https://docs.percona.com/percona-monitoring-and-management/3/apps/mysql-backup.md): run and schedule MySQL backups using XtraBackup, Mydumper, or Binlog, and restore from them.
- [Support diagnostics](https://docs.percona.com/percona-monitoring-and-management/3/apps/support-diagnostics.md): collect diagnostic data from your hosts and send it directly to your Percona support case in ServiceNow.

More operations and database types will be added in future releases.

The **Apps** menu lists the apps that are enabled in PMM Extensions. An app you disable leaves the menu, and its page says that it’s disabled. If PMM can’t reach PMM Extensions, the menu shows **Support diagnostics** and **MySQL Backups**.

## Get started

To enable the available apps and the **Apps** menu, [deploy PMM Extensions](https://docs.percona.com/percona-monitoring-and-management/3/apps/deploy-pmm-extensions.md).
