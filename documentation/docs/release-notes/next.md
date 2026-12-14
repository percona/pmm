# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15428](https://perconadev.atlassian.net/browse/PMM-15428): Fixed an issue where, in **Query Analytics > Real-time**, a cluster whose sessions weren't all running showed **Unspecified**, which hid the services in **Error** or **Down**. The cluster row now shows how many services are running, for example **1 of 3 running**, and hovering over that count lists each service's status and the reason its agent reported. For how to fix a session that won't start, see [Troubleshooting](../use/qan/QAN-realtime-analytics.md#session-wont-start).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
