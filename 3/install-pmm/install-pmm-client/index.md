> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# PMM Client installation overview

PMM Client is the component of Percona Monitoring and Management (PMM) that collects metrics from your database servers and sends them to PMM Server for analysis and visualization.

Common installation process at a glance

While specific steps vary by deployment method, the general installation process includes:

1. Install PMM Client using your preferred method and register the Client node with your PMM Server.
1. Add database services for monitoring.
1. Verify monitoring data in the PMM web interface.

## Prerequisites

Complete these steps to prepare your system for PMM installation:

- [Check system requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/prerequisites.md) to ensure your environment meets the minimum criteria.
- [Install and configure PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/index.md) using your preferred deployment method. You’ll need PMM Server’s IP address or hostname to configure PMM Client.
- [Set up firewall rules](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md) to allow communication between PMM Client and PMM Server.
- Create monitoring users with necessary permissions for your database
- Check that you have administrator access to install PMM Client

## Deployment options

Install PMM Client using one of the following deployment methods:

| **Your setup**                                               | **Recommended deployment**                                                                                                              |
| ------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------- |
| **Production** environments on supported Linux distributions | **[Package Manager →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/package_manager.md)** |
| Unsupported Linux distributions or **non-root** installation | **[Binary Package →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/binary_package.md)**   |
| **Containerized** environments or testing                    | **[Docker →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/docker.md)**                   |
| **Kubernetes** environment                                   | **[Kubernetes →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/kubernetes.md)**           |

## Connect services

Each database service requires specific configuration parameters. Configure your service according to its service type:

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

### Modifying service configurations

If you need to modify the configuration of a service you’ve already added, you’ll need to [remove the service](https://docs.percona.com/percona-monitoring-and-management/3/use/remove-services.md) and re-add it with the new parameters.

## Next steps

- [Connect database services](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/index.md) for monitoring
- [Configure optimization settings](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mysql/improve_perf.md) for specific database types
- [Optimize resource usage with centralized vmagent settings](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.md#configure-vmagent-on-pmm-client)
