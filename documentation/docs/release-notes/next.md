# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-12362](https://perconadev.atlassian.net/browse/PMM-12362): PMM Client from RPM or DEB packages no longer runs as `root`, so a security flaw in PMM Client can't give an attacker full control of your hosts. Some features need more access after the upgrade, see [Breaking changes](#breaking-changes).

## ✅ Fixed issues

## 🔶 Known issues

## ⚠️ Breaking changes {% raw %}{#breaking-changes}{% endraw %}

Check these changes before you upgrade. Some need you to do something first, and others change how PMM works afterwards.

=== "Before you upgrade"

    Do these first, so that PMM starts and works as expected after the upgrade:

    - **PMM Client no longer runs as `root`:** if you installed it from RPM or DEB packages, some features stop working until you [give PMM Client access to them](../install-pmm/install-pmm-client/service-permissions.md#features-that-need-more-access), such as Query Analytics from the MySQL slow query log, MySQL backups and MongoDB Operations.

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
