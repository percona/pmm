# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-16040](https://perconadev.atlassian.net/browse/PMM-16040): When [Operations for MongoDB](../use/mongodb-operations.md) installs a replica set, it now starts `mongod` on every node with authentication and the keyfile on from the first start. It creates the administrator and the PMM monitoring user from one node, over `127.0.0.1`. Let running installs finish, or abort them, before you upgrade.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
