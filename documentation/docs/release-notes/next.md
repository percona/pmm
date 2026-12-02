# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-15194](https://perconadev.atlassian.net/browse/PMM-15194): PMM now encrypts every credential it stores in a new format, including Valkey TLS certificates and keys and the S3 credentials of backup locations, which earlier versions stored unencrypted. Each credential is bound to the field it is stored in, so a value copied into another field doesn't decrypt. The first start after the upgrade re-encrypts the stored credentials with your existing key, and keeps the values it rewrites in a backup file. It also repairs credentials that key rotation corrupted before PMM 3.9.1, which the [PMM 3.9.1 release notes](3.9.1.md) asked you to re-add, using the previous key that the rotation left next to the key file. PMM Server no longer generates a new key when its key file is missing or doesn't match the stored credentials: it refuses to start instead. Back up the key file with your PMM data before you upgrade, because you can't downgrade afterward. In high availability mode, stop every PMM Server node before the upgrade, also with the PMM HA Helm chart. For details, see [Upgrade from PMM 3.11.0 or earlier](../admin/security/data_encryption.md#upgrade-from-pmm-3110-or-earlier).

## 📈 Improvements

- [PMM-15878](https://perconadev.atlassian.net/browse/PMM-15878): The **Clusters** tab on **MongoDB > Operations > Fleet** is redesigned. A **Fleet health** card shows how many clusters are healthy, and **Show unhealthy clusters** filters the list to the rest. An **Alerts** card shows the alerts firing on cluster members, or how many MongoDB alert rules watch the clusters. Search and the **Health**, **Type**, **Environment** and new **Version** filters sit in one bar, and each filter option shows how many clusters it matches. You can group clusters by health status, environment, type or version. Each cluster's health now says why, for example which member is down, the member count turns red while a member is down, and a clock marks a cluster with a member not observed for more than 5 minutes. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-fleet-health).
- [PMM-15879](https://perconadev.atlassian.net/browse/PMM-15879): Each cluster on **MongoDB > Operations > Fleet** now opens a cluster details page. It shows the cluster's health and members with their database and infrastructure metrics, the key replica set readings at a glance, firing alerts, failed advisor checks and recent events, the last 7 days of oplog window and replication lag, and the last hour's workload and read routing. For details, see [Operations for MongoDB](../use/mongodb-operations.md#view-cluster-details).

## ✅ Fixed issues

- [PMM-15773](https://perconadev.atlassian.net/browse/PMM-15773): Fixed an issue where a node could stop sending metrics when another `vmagent` process held the metrics queue of PMM Client. PMM Client now stops a `vmagent` that was left running from before it started. If another process takes the queue later, PMM Client logs which process holds it. PMM Server load no longer rises while a `vmagent` keeps failing to start.

- [PMM-15364](https://perconadev.atlassian.net/browse/PMM-15364): Fixed an issue where, on a PMM Server without internet access, the Home dashboard took up to a minute to load and PMM showed **Internal server error.** The Home dashboard now loads right away. The update check stops after 10 seconds, and PMM shows **Failed to check for PMM Server updates.** To skip the check in an air-gapped environment, turn off [Check for updates](../configure-pmm/advanced_settings.md#check-for-updates).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
