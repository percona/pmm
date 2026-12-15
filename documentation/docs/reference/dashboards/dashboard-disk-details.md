# Disk Details

![!image](../../images/PMM_Disk_Details.jpg)

## Mountpoint Usage

Shows the percentage of disk space utilization for every mountpoint defined on the system. The value matches the `Use%` column of `df`: space the filesystem reserves for the root user counts as used, so a mountpoint shows 100% when applications can no longer write to it. Having mountpoints close to 100% space utilization is not good because of the risk of a "disk full" error that can block services or cause a system crash.

If a mountpoint is close to 100%, consider removing unused files or expanding the space allocated to the mountpoint.

## Mountpoint

Shows disk space usage for the specified mountpoint. Disk space is displayed in gigabytes (GB) for easier interpretation.

**Used** is the amount of space used.

**Free** is the amount of space available to applications, the `Avail` column of `df`. It doesn't include space the filesystem reserves for the root user, so **Used** and **Free** can add up to less than **Total**.

**Total** is the total disk space allocated to the mountpoint.

Having *Free* close to zero is not good because of the risk of a "disk full" error that can block services or cause a system crash.

If Free is close to zero, consider removing unused files or expanding the space allocated to the mountpoint.

## Disk Latency

Shows average latency for read and write IO operations, per operation across all selected devices. On heavily loaded storage, higher than typical latency means saturation, a frequent cause of performance problems. It can also mean an internal storage problem.

## Disk Operations

Shows the number of physical IOs (reads and writes) different devices are serving. Spikes in the number of IOs served often correspond to performance problems due to IO subsystem overload.

## Disk Bandwidth

Shows the volume of reads and writes the storage is handling. This can be a better measure of IO capacity usage for network-attached and SSD storage, as it is often bandwidth limited. The amount of data being written to disk can be used to estimate flash storage lifetime.

## Disk Load

Shows how much disk was loaded for reads or writes as the average number of outstanding requests over different time periods. High disk load is a good measure of actual storage utilization. Different storage types handle load differently—some will show latency increases at low loads, while others can handle higher loads without problems.

## Disk IO Utilization

Shows the percentage of time when at least one IO request was in flight, the same value as `%util` in `iostat`. When more than one device is selected, it shows the busiest device. This isn't a good measure of true IO capacity, so check the **Disk Latency** and **Disk Load** panels instead.

## Avg Disks Operations Merge Ratio

Shows how effectively the operating system is able to merge logical IO requests into physical requests. This is a good measure of IO locality, which can be used for workload characterization. When more than one device is selected, it shows the ratio across them.

## Disk IO Size

Shows the average size of a single disk operation. When more than one device is selected, it shows the average across them.