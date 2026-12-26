# MySQL Group Replication Summary

![!image](../../images/PMM_MySQL_Group_Replication_Summary.jpg)


## Overview

- PRIMARY Service
- Group Replication Service States
- Replication Group Members
- Replication Lag
- Replication Delay
- Transport Time

## Transactions

- Transaction Details
- Applied Transactions
- Sent Transactions
- Checked Transactions
- Rolled Back Transactions
- Transactions Row Validating
- Transactions in the Queue for Checking
- Received Transactions Queue

## Conflicts

- Detected Conflicts

## Flow Control, Resource Manager, Primary Election (MySQL 9.7+)

This row shows why writes slow down, why a member leaves the group and how each new primary was chosen. It needs MySQL or Percona Server 9.7 or later, with these Group Replication components installed on every member:

```sql
INSTALL COMPONENT 'file://component_group_replication_flow_control_stats';
INSTALL COMPONENT 'file://component_group_replication_resource_manager';
INSTALL COMPONENT 'file://component_group_replication_elect_prefers_most_updated';
```

On older versions, or without the components, the panels stay empty.

### Flow control

Flow control slows down writers while a member's certifier or applier queue is over its threshold. The following panels show how much:

- **Throttled Transactions**: transactions per second that flow control held back before they could commit.
- **Time Throttled**: seconds per second that transactions spent waiting for flow control.
- **Throttled Sessions**: the most sessions that waited for flow control at the same time.

### Resource Manager

The Resource Manager checks each secondary every 5 seconds and expels it after 10 checks in a row over a limit. It doesn't monitor the primary, and it doesn't expel a member during `group_replication_resource_manager.quarantine_time` after the member joins (3600 seconds by default). The following panels show how close each secondary is to a limit:

- **Channel Lag**: how far the applier and recovery channels of each secondary lag behind the primary. The limits are `group_replication_resource_manager.applier_channel_lag` and `group_replication_resource_manager.recovery_channel_lag`.
- **System Memory Used**: the share of the host's memory in use, from every process on the host, with the `group_replication_resource_manager.memory_used_limit` of each member as a dashed line.
- **Resource Manager Threshold Hits**: checks over a limit, by cause.
- **Resource Manager Evictions**: when the Resource Manager expelled a secondary, by cause.

### Primary election

When the primary leaves, the group elects the most up-to-date member. The following panels show these elections:

- **Primary Elections**: automatic elections that picked the most up-to-date member. Switches made with `group_replication_set_as_primary()` aren't counted.
- **Last Election Backlog**: at the last election, how many more transactions the new primary had than the next most up-to-date member.
