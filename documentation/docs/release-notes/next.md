# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16040](https://perconadev.atlassian.net/browse/PMM-16040): When [Operations for MongoDB](../use/mongodb-operations.md) installs a replica set, it now starts `mongod` on every node with authentication and the keyfile on from the first start. It creates the administrator and the PMM monitoring user from one node, over `127.0.0.1`. Let running installs finish, or abort them, before you upgrade.

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-15796](https://perconadev.atlassian.net/browse/PMM-15796): **MongoDB > Operations** now checks every precondition it can before an install starts, and reports every problem at once instead of one at a time. The **Nodes** page and the install form block a node whose scans are failing, whose last scan couldn't reach Percona's repository, or that has no package manager. The install form refuses a replica set name already used in the same environment and cluster, and nodes that run different Linux distributions. With the default data path, it blocks a node whose last scan found less than 5 GiB free. Before the install changes anything on the nodes, its pre-check also makes sure that every node resolves the name of every member and, on Ubuntu, that `curl` is installed. **Install MongoDB** on the **Automations** page now opens the **Nodes** page filtered to **Ready to install**. For details, see [Operations for MongoDB](../use/mongodb-operations.md#check-your-nodes).
- [PMM-15974](https://perconadev.atlassian.net/browse/PMM-15974): When a node or service in **MongoDB > Operations** shows **Database authentication failed** from a scan made before PMM 3.12.0, its hint no longer tells you to check a credentials file. Starting with PMM 3.12.0, scans don't log in to MongoDB, so the next scan clears the error. [Operations for MongoDB](../use/mongodb-operations.md#how-scans-connect-to-mongodb) no longer tells you to create the `/root/.mongodb_uri` file.
- [PMM-15683](https://perconadev.atlassian.net/browse/PMM-15683): **MongoDB > Operations > Settings** now shows the range each number field accepts, for example **A whole number from 1 to 8**, and refuses a value outside it before you save. When PMM Extensions refuses a save or reset, the page lists each reason on a readable line that names the fields it applies to by their labels, instead of raw JSON. **Period** no longer offers `seconds`: the scan schedule now takes minutes, hours or days, from 10 minutes to 1 day. If a value you saved before the upgrade is outside its new range, PMM Extensions ignores it and uses the value from the deployment's configuration, or the default. For example, a scan schedule saved in seconds goes back to every 10 minutes by default. PMM Extensions also ignores saved values that break a rule between fields. For example, **Repository timeout** and **MongoDB connect timeout** can now add up to at most half of **Scan job timeout**. To use different values, save ones that meet the new limits. For details, see [Operations for MongoDB](../use/mongodb-operations.md#change-the-scan-schedule).

## ✅ Fixed issues

- [PMM-15921](https://perconadev.atlassian.net/browse/PMM-15921): Fixed an issue where installing a MongoDB replica set from **MongoDB > Operations** could show as running forever, with nodes stuck on **Installing**. Installs that are already stuck recover after you upgrade. If something goes wrong, the install now shows which node failed and why, so you know [what to fix](../use/mongodb-operations.md#an-install-fails-or-has-to-stop).

- [PMM-15922](https://perconadev.atlassian.net/browse/PMM-15922): Fixed an issue where [Operations for MongoDB](../use/mongodb-operations.md) showed incorrect replication lag, free connections, and CPU usage for replica set members, especially after a primary and a secondary switched roles.

- [PMM-15923](https://perconadev.atlassian.net/browse/PMM-15923): Fixed several issues in **MongoDB > Operations**. Search on **Nodes** and on the **Services** tab of **Fleet** now matches only node and service names, and addresses and endpoints while their columns are shown, so a search no longer returns unrelated rows. Scanning one node no longer disables **Scan** on every other node. A failed install now says why, under the install summary and when you hover over its status. A new scan no longer collapses a scan group that you have expanded on the **Scans** tab. For details, see [Operations for MongoDB](../use/mongodb-operations.md).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
