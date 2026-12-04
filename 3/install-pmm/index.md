> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# PMM installation overview

Installing Percona Monitoring and Management (PMM) involves setting up a central PMM Server and distributed PMM Clients that work together to monitor your database environment.

PMM Server provides the web interface with dashboards and analytics, while PMM Clients collect data from your databases with minimal performance impact and send it back to PMM Server for analysis and visualization.

## What the installation involves

The PMM installation consists of three main steps that need to be completed in sequence:

1. [Install PMM Server](#1-install-pmm-server): centralized platform that collects, analyzes, and visualizes your monitoring data
1. [Install PMM Clients](#2-install-pmm-client): lightweight agents on each database host that collect metrics without impacting performance
1. [Configure monitoring services](#3-add-services-for-monitoring): connect PMM to your database instances, select which metrics to collect, and customize monitoring parameters

## Plan the installation

Before ou install PMM, ensure your environment is properly prepared:

- [Choose a deployment strategy](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/choose-deployment.md) based on your environment needs.
- [Verify hardware requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/hardware_and_system.md) to ensure your system meets the necessary specifications.
- [Configure your network](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md) for the required connections.

### PMM Server deployment options

Compare the available deployment methods to choose what works best for your setup. For a fast evaluation setup, Docker is the quickest option. For production environments, consider your existing infrastructure stack and operational preferences when choosing between Docker or Kubernetes (Helm) deployments:

| Deployment method                                                                                                                              | Best for                              | Advantages                                                                                                                | Considerations                                                             |
| ---------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| [Docker](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/index.md)       | Quick setup, development environments | • Fast deployment • Easy to manage • Runs without root privileges • Minimal resource overhead                             | • Requires Docker knowledge • May need additional network configuration    |
| [Podman](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md)       | Security-conscious environments       | • Rootless by default • Enhanced security • Docker-compatible commands • No daemon required                               | • Requires Podman installation • Less common than Docker                   |
| [Helm](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/index.md)           | Kubernetes and OpenShift environments | • Native Kubernetes deployment • Scalable and orchestrated • ConfigMap and Secret management • Ingress controller support | • Requires Kubernetes cluster • Helm knowledge needed • More complex setup |
| [Amazon AWS](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/aws/deploy_aws.md) | AWS cloud deployments                 | • Wizard-driven install • Rootless deployment • Integrated with AWS services                                              | • Paid service, incurs infrastructure costs • AWS-specific deployment      |

## Installation steps

### 1. Install PMM Server

Install and run at least one PMM Server using one of the following deployment methods. If you’re not sure which deployment method is best for your environment, check out this [Choose a PMM deployment strategy](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/choose-deployment.md) topic for a comparison of your options.

**Docker**

Run PMM Server as a Docker container

[**Get started with Docker deployment**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/index.md)

**Podman**

Run PMM Server as a rootless Podman container

[**Get started with Podman deployment**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md)

**Helm**

Deploy PMM Server on Kubernetes or OpenShift clusters

[**Get started with Kubernetes deployment**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/index.md)

**AWS Marketplace**

Deploy PMM Server from AWS Marketplace

[**Get started with AWS deployment**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/aws/deploy_aws.md) .

### 2. Install PMM Client

Install and run PMM Client on every node where there is a service you want to monitor. Choose the installation method that best fits your environment:

#### Client installation options

**With package manager**

[Linux package](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/package_manager.md): Use `apt`, `apt-get`, `dnf`, `yum`. The package manager automatically selects the correct version for your architecture.

**With binary package**

[Binary package](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/binary_package.md): Download the appropriate `.tar.gz` file for your architecture (x86_64 or ARM64).

**With Docker**

[Running PMM Client as a Docker container](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/docker.md) simplifies deployment across different architectures and automatically selects the appropriate image for your architecture (x86_64 or ARM64).

### 3. Add services for monitoring

After installing PMM Client, configure the nodes and services you want to monitor.

PMM supports monitoring across the following database technologies, cloud services, proxy services, and system metrics:

**Database services**

Monitor relational and NoSQL database instances:

- [MySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mysql/mysql.md) and variants (Percona Server for MySQL, Percona XtraDB Cluster, MariaDB)
- [MongoDB](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/mongodb.md)
- [PostgreSQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/postgresql.md)
- [Valkey/Redis](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/valkey-redis.md)

**Cloud services**

Monitor cloud-hosted database services and platforms:

- [Microsoft Azure](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/azure.md)
- [Google Cloud Platform](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/google.md)
- [Amazon RDS](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/aws.md)

**System & infrastructure**

Monitor system resources and infrastructure components:

- [Linux systems](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/linux.md)
- [Remote instances](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/remote.md)
- [External services](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/external.md)

**Proxy services**

Monitor database proxy and load balancing services:

- [ProxySQL](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/proxysql.md)
- [HAProxy](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/connect-database/haproxy.md)
