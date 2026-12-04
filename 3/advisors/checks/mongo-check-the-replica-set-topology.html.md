> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Check the replica set topology

## Description

This advisor returns a warning if the replica set has less than 3 members.

## Resolution

The recommended configuration for a replica set is minimum 3 data bearing members.

This kind of topology ensures high availability and resilience in the case of network partitioning (the “split brain” condition).

## Need more support from Percona?

Percona experts bring years of experience in tackling tough database performance issues and design challenges.
