> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Troubleshooting checklist

The following questions might help you identify the origin of the problem while using Percona Monitoring and Management:

1. Are you using the latest PMM version?
1. Did you check the known issues section in the Release Notes for that particular PMM release?
1. Are you receiving any error messages?
1. Do the logs contain any messages about the problem? See Message logs and Trace logs for more information.
1. Does the problem occur while configuring PMM, such as:
   - Does the problem occur while you configure a specific function?
   - Does the problem occur when you perform a particular task?
1. Are you using the recommended [authentication](https://docs.percona.com/percona-monitoring-and-management/3/api/authentication.md#authenticate) method?
1. Does your system’s firewall allow TCP traffic on the [ports](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/plan-pmm-installation/network_and_firewall.md#essential-ports) used by PMM?
1. Have you allocated enough [disk space](https://www.percona.com/blog/how-much-disk-space-should-i-allocate-for-percona-monitoring-and-management/) for installing PMM? If not, check the disk allocation space.
1. Are you using a Technical Preview feature? Technical Preview features are not production-ready and should only be used in testing environments. For more information, see the relevant Release Notes.
1. For installing the PMM client, are you using a package other than a binary package without root permissions?
1. Is your [PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/index.md) installed and running with a known IP address accessible from the client node?
1. Is the [PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md) installed, and is the node registered with PMM Server?
1. Is PMM Client configured correctly and has access to the config file?
1. For monitoring MongoDB, do you have adminUserAnyDatabase or superuser role privilege to any database servers you want to monitor?
1. For monitoring Amazon RDS using PMM, is there too much latency between PMM Server and the Amazon RDS instance?
1. Have you upgraded the PMM Server before you upgraded the PMM Client? If yes, there might be configuration issues, thus leading to failure in the client-server communication, as PMM Server might not be able to identify all the parameters in the configuration.
1. Is the PMM Server version higher than or equal to the PMM Client version? Otherwise, there might be configuration issues, thus leading to failure in the client-server communication, as PMM Server might not be able to identify all the parameters in the configuration.
