> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Connect databases to PMM

Percona Monitoring and Management (PMM) supports monitoring for MySQL/MariaDB, PostgreSQL, MongoDB, and various cloud database services.

## Supported database technologies

- [MySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mysql/mysql.md) (and variants Percona Server for MySQL, Percona XtraDB Cluster, MariaDB)
- [MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb.md)
- [PostgreSQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md)
- [Valkey/Redis](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/valkey-redis.md)
- [ProxySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/proxysql.md)
- [Amazon RDS](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/aws.md)
- [Microsoft Azure](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/azure.md)
- [Google Cloud Platform](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/google.md) (MySQL and PostgreSQL)
- [Linux](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/linux.md)
- [External services](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/external.md)
- [HAProxy](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/haproxy.md)
- [Remote instances](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/remote.md)

| Database type                                                                                                                                | Local monitoring | Remote monitoring | Query Analytics (QAN) | Performance schema | Backup integration |
| -------------------------------------------------------------------------------------------------------------------------------------------- | ---------------- | ----------------- | --------------------- | ------------------ | ------------------ |
| [MySQL/MariaDB](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mysql/mysql.md) | ✔                | ✔                 | ✔                     | ✔                  | ✔                  |
| [PostgreSQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md)     | ✔                | ✔                 | ✔                     | ✔                  | ✘                  |
| [MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb.md)           | ✔                | ✔                 | ✔                     | ✔                  | ✔                  |
| [Valkey/Redis](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/valkey-redis.md) | ✔                | ✔                 | ✘                     | ✘                  | ✘                  |
| [AWS RDS/Aurora](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/aws.md)        | ✘                | ✔                 | ✔                     | ✔                  | ✘                  |
| [Azure Database](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/azure.md)      | ✘                | ✔                 | ✔                     | ✔                  | ✘                  |
| [Google Cloud SQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/google.md)   | ✘                | ✔                 | ✔                     | ✔                  | ✘                  |
| [ProxySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/proxysql.md)         | ✔                | ✔                 | ✘                     | ✘                  | ✘                  |
| [HAProxy](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/haproxy.md)           | ✔                | ✔                 | ✘                     | ✘                  | ✘                  |

## Modify existing services

To change the parameters of a previously-added service, remove the service and re-add it with the new parameters.

## New to PMM?

If you’re setting up monitoring for the first time, follow the installation and setup instructions in the [PMM installation overview](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/index.md).
