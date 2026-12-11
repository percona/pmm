# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-15796](https://perconadev.atlassian.net/browse/PMM-15796): **MongoDB > Operations** now checks every precondition it can before an install starts, and reports every problem at once instead of one at a time. The **Nodes** page and the install form block a node whose scans are failing, whose last scan couldn't reach Percona's repository, or that has no package manager. The install form refuses a replica set name already used in the same environment and cluster, and nodes that run different Linux distributions. With the default data path, it blocks a node whose last scan found less than 5 GiB free. Before the install changes anything on the nodes, its pre-check also makes sure that every node resolves the name of every member and, on Ubuntu, that `curl` is installed. **Install MongoDB** on the **Automations** page now opens the **Nodes** page filtered to **Ready to install**. For details, see [Operations for MongoDB](../use/mongodb-operations.md#check-your-nodes).
- [PMM-15974](https://perconadev.atlassian.net/browse/PMM-15974): [Scans in Operations for MongoDB](../use/mongodb-operations.md#how-scans-connect-to-mongodb) no longer need MongoDB credentials, so you don't have to keep a MongoDB password in plain text in `/root/.mongodb_uri` for them. On MongoDB 8.1 and later, if the server requires a login, scans can't show its running version.

## ✅ Fixed issues

- [PMM-15921](https://perconadev.atlassian.net/browse/PMM-15921): Fixed an issue where installing a MongoDB replica set from **MongoDB > Operations** could show as running forever, with nodes stuck on **Installing**. Installs that are already stuck recover after you upgrade. If something goes wrong, the install now shows which node failed and why, so you know [what to fix](../use/mongodb-operations.md#an-install-fails-or-has-to-stop).

- [PMM-15922](https://perconadev.atlassian.net/browse/PMM-15922): Fixed an issue where [Operations for MongoDB](../use/mongodb-operations.md) showed incorrect replication lag, free connections, and CPU usage for replica set members, especially after a primary and a secondary switched roles.

- [PMM-15923](https://perconadev.atlassian.net/browse/PMM-15923): Fixed several issues in **MongoDB > Operations**. Search on **Nodes** and on the **Services** tab of **Fleet** now matches only node and service names, and addresses and endpoints while their columns are shown, so a search no longer returns unrelated rows. Scanning one node no longer disables **Scan** on every other node. A failed install now says why, under the install summary and when you hover over its status. A new scan no longer collapses a scan group that you have expanded on the **Scans** tab. An install on an Ubuntu node no longer leaves the downloaded packages on the node. For details, see [Operations for MongoDB](../use/mongodb-operations.md).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
