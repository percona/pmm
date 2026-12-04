> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# PMM Server installation overview

PMM Server is the central component of Percona Monitoring and Management (PMM) that collects, analyzes, and visualizes monitoring data from your database environment.

Common installation process at a glance

While specific steps vary by deployment method, the general installation process includes:

1. Deploy PMM Server using your preferred method.
1. Access the PMM web interface (default: `https://your-server-address`)
1. Log in with default credentials (username: `admin`, password: `admin`).
1. Change the default password.
1. Configure PMM Server settings.

## Before you begin

Before installing PMM Server, make sure to first read the [Hardware and system requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/hardware_and_system.md) and the [Network and firewall requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md).

## Deployment options

Install and run at least one PMM Server using one of the following deployment methods:

| Environment/Requirement     | Recommended method           | Documentation Link                                                                                                                                        |
| --------------------------- | ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Kubernetes** environments | Helm chart                   | [Helm installation guide →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/index.md) |
| **Quick setup** needs       | Docker container             | [Docker guide →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/index.md)          |
| **Security-focused** setups | Podman (rootless containers) | [Podman instructions →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md)   |
| **AWS cloud** deployments   | AWS Marketplace              | [AWS instructions →](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/aws/deploy_aws.md)    |

## Next steps

After installing PMM Server:

- [Install PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md) on hosts you want to monitor
- [Connect databases for monitoring](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/index.md)
