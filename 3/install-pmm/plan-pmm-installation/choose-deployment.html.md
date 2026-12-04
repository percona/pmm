> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Choose a PMM deployment strategy

Whether you’re monitoring a single database or managing hundreds across your organization, it’s important to select the appropriate deployment approach for both PMM Server and PMM Client components.

Plan your PMM architecture to align with your infrastructure, growth expectations, and operational needs.

## PMM architecture overview

PMM can be deployed in flexible ways depending on your infrastructure and monitoring needs. Its architecture consists of two main components:

- [PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/index.md): The central component that stores, analyzes, and visualizes monitoring data
- [PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md): The distributed component installed on database hosts to collect metrics

## Planning considerations

### Hardware and network requirements

For detailed hardware and network specifications, see:

- [Hardware and system requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/hardware_and_system.md)
- [Network and firewall requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md)

### Architecture considerations

- Consider network segmentation and access controls
- Plan user authentication and authorization strategy
- Evaluate TLS certificate requirements (self-signed vs custom certificates)
- For high-security environments, consider Podman’s rootless container capabilities
- Both binary installation and Docker containers can be run without `root` privileges, enhancing security
- Plan backup strategy early. Different deployment methods have different backup requirements and capabilities.

For information on PMM’s architecture, see [PMM architecture](https://docs.percona.com/percona-monitoring-and-management/3/reference/index.md).

## PMM Server deployment options

| **Method**                                                                                                                                         | **Best for**                      | **Advantages**                                                  | **Considerations**                                                             |
| -------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------ |
| [**Docker**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/index.md)       | Development, testing & production | ✔ Quick setup ✔ Simple upgrades ✔ Works in various environments | ⚠ Requires Docker knowledge ⚠ May need additional configuration for production |
| [**Podman**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/index.md)       | Security-focused setups           | ✔ Rootless containers ✔ Enhanced security ✔ OCI-compatible      | ⚠ Requires Podman installation & knowledge                                     |
| [**Helm**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/index.md)           | Cloud-native environments         | ✔ Scalable & high availability ✔ Kubernetes-native              | ⚠ Requires existing Kubernetes cluster ⚠ More complex setup                    |
| [**Amazon AWS**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/aws/deploy_aws.md) | AWS-based environments            | Seamless AWS integration, easy provisioning                     | Monthly subscription costs, AWS infrastructure costs                           |

## PMM Client deployment options

| Deployment method                                                                                                                     | Best for                     | Advantages                                | Considerations                                   |
| ------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------- | ----------------------------------------- | ------------------------------------------------ |
| [**Package Manager**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/package_manager.md) | Standard Linux environments  | • Easy install • Native to OS             | • OS-specific • Requires repo access             |
| [**Binary Package**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/binary_package.md)   | Custom/isolated environments | • Portable • Minimal dependencies         | • Manual install & updates                       |
| [**Docker**](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/docker.md)                   | Containerized hosts          | • Consistent environment • Easy to manage | • Requires Docker • Needs access to host metrics |

## Recommended deployment patterns

Based on the scale and environment of your monitoring needs, we recommend different deployment patterns:

**Small-scale (1-30 database instances)**

- **PMM Server**: Docker
- **PMM Client**: Package Manager
- **Implementation tips**:
  - for Docker, use the easy install script for quick setup
  - consider backup options early, even for small deployments
- **Ideal for**: Small businesses, development environments, initial deployments

**Medium (31-200)**

- **PMM Server**: Docker with volume storage or Kubernetes
- **PMM Client**: Package Manager or Docker
- **Implementation tips**:
  - use Docker volumes instead of host directories for better data management
  - consider setting up high availability for production environments
  - implement regular backup procedures for monitoring data
- **Ideal for**: Mid-sized companies, production environments

**Large (200+)**

- **PMM Server**: Kubernetes with proper resource allocation
- **PMM Client**: Automated deployment via package manager
- **Implementation tips**:
  - use infrastructure as code to manage deployments
  - consider distributed monitoring architecture
  - implement proper monitoring of the PMM Server itself
- **Ideal for**: Large enterprises, mission-critical database fleets

**Cloud-based database monitoring**

- **PMM Client**: Package Manager or automated cloud deployment
- **PMM Remote**: For monitoring cloud database services (RDS, Azure DB, Cloud SQL)
- **Implementation tips**:
  - use cloud-native storage options for better performance
  - leverage auto-scaling groups for handling variable loads
  - consider network costs when planning your architecture
- **Ideal for**: Cloud-native companies, hybrid cloud environments

## Deployment planning checklist

Review this checklist to help you plan and size your monitoring environment and ensure your PMM environment is efficient, secure, and scalable from day one:

✓ Inventory of systems - Document all database instances that need monitoring

✓ [Estimate monitoring scope](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/hardware_and_system.md#storage-planning) - Calculate number of instances and expected metric volume

✓ [Size the PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/hardware_and_system.md) - Determine hardware requirements based on monitoring load

✓ [Choose Server deployment method](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/index.md) - Select the appropriate PMM Server installation option

✓ [Select Client install methods](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md) - Identify the best PMM Client setup for each system type

✓ [Verify network access](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md) - Ensure proper connectivity and firewall rules are in place

✓ [Plan data retention](https://docs.percona.com/percona-monitoring-and-management/3/configure-pmm/advanced_settings.md#data-retention) - Establish backup and disaster recovery processes

✓ [Define maintenance](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/index.md) - Create upgrade and patching procedures for PMM components

## Next step

[Hardware and system requirements](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/hardware_and_system.md)
