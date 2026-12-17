# Database management apps   

!!! warning "Tech Preview"
    These apps are not production-ready. Use them for testing and feedback only.

PMM Apps extend PMM with database management capabilities. They enable you to run and track operations on your database hosts directly from PMM, without SSH access.

## Available apps

- [MySQL Backups](mysql-backup.md): run and schedule MySQL backups using XtraBackup, Mydumper, or Binlog, and restore from them.
- [Support diagnostics](support-diagnostics.md): collect diagnostic data from your hosts and send it directly to your Percona support case in ServiceNow.

More operations and database types will be added in future releases.

The main menu lists the apps that are enabled in PMM Extensions: Support diagnostics as **Diagnostics** in the **Analyze** section, and every other app under **Apps**. An app you disable leaves the menu, and its page says that it's disabled. If PMM can't reach PMM Extensions, the menu shows **Diagnostics** and **MySQL Backups**.

## Get started

To enable the available apps and the **Apps** menu, [deploy PMM Extensions](deploy-pmm-extensions.md).