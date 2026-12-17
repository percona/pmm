# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-16041](https://perconadev.atlassian.net/browse/PMM-16041): [Operations for MongoDB](../use/mongodb-operations.md) now deletes the MongoDB passwords and replica set keyfile that it generates for an install. PMM deletes them once it registers the replica set's services. If the install fails or starts rolling back, PMM deletes them at that point. After the upgrade, PMM also deletes the passwords and keyfiles that earlier installs no longer need.

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
