# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-15974](https://perconadev.atlassian.net/browse/PMM-15974): When a node or service in **MongoDB > Operations** shows **Database authentication failed** from a scan made before PMM 3.12.0, its hint no longer tells you to check a credentials file. Starting with PMM 3.12.0, scans don't log in to MongoDB, so the next scan clears the error. [Operations for MongoDB](../use/mongodb-operations.md#how-scans-connect-to-mongodb) no longer tells you to create the `/root/.mongodb_uri` file.

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
