# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-15212](https://perconadev.atlassian.net/browse/PMM-15212): The **Alerts > Templates** page and the **Create alert rule from template** form are now part of the PMM UI. You can filter templates by category, source, severity and **Dynamic** thresholds, see a template's details next to the list, and share a link to them. When you add or edit a template, PMM checks it as you type and shows what changes. For details, see [Alert templates](../alert/templates_list.md).

## ✅ Fixed issues

## 🔶 Known issues

## ⚠️ Breaking changes {% raw %}{#breaking-changes}{% endraw %}

### 🗓️ Plan ahead

PMM 3.15.0 removes PostgreSQL 14 from PMM Server, which [PMM 3.11.0 deprecated](3.11.0.md#postgresql-14-deprecated-in-pmm-server). Check whether this affects you, so you can prepare before you upgrade to it:

| What's removed | What to do |
|----------------|------------|
| PostgreSQL 14 in PMM Server. External PostgreSQL needs version 15 or later. | [Upgrade from PMM 3.9.1 or earlier](../pmm-upgrade/prepare_postgresql_14_removal.md) and [check your external PostgreSQL version](../pmm-upgrade/prepare_postgresql_14_removal.md#external-database) before 3.15.0 |

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
