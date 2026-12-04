> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Connect Linux databases to PMM

## Supported Linux distributions

PMM Client supports collecting system metrics from various Linux distributions:

- Red Hat/CentOS/Oracle Linux 8, 9 and 10
- Amazon Linux 2023 (native support added in PMM 3.2.0)
- Debian 12 (Bookworm) and 13 (Trixie)
- Ubuntu 22.04 (Jammy), 24.04 (Noble) and 26.04 (Resolute)

## Add Linux monitoring

When you register a node using the PMM Client, system metrics collection is enabled by default:

```bash
pmm-admin config --server-url=https://admin:admin@pmm-server-ip:443
```

## Viewing Linux metrics

To view collected Linux metrics:

1. Go to the **Operating system > Overview** dashboard.
1. Select your node from the **Node Names** dropdown menu.
1. Explore additional OS-specific dashboards for more detailed metrics:
   - **OS > Node Summary**
   - **OS > CPU Utilization Details**
   - **OS > Disk Details**
   - **OS > Memory Details**
   - **OS > Network Details**
   - **OS > Node Temperature Details**
   - **OS > NUMA Details**
   - **OS > Processes Details**

## Related topics

- [Install PMM Client](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-client/index.md)
- [Operating System dashboard reference](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-node-summary.md)
- [Troubleshooting PMM](https://docs.percona.com/percona-monitoring-and-management/3/troubleshoot/index.md)
