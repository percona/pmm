# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

## ✅ Fixed issues

- [PMM-16131](https://perconadev.atlassian.net/browse/PMM-16131): Fixed an issue where, with [debug or trace logging](../install-pmm/install-pmm-server/deployment-options/docker/env_var.md#debugging-and-troubleshooting) turned on, `pmm-managed.log` recorded session cookies, API tokens and passwords, including the ones that your nodes connect with. PMM Server now shows these values as `***REDACTED***`. If you shared logs collected with debug or trace logging on, sign out all sessions and replace the passwords and tokens that they could contain, including [the tokens of your nodes](../use/commands/pmm-agent.md#replace-a-nodes-service-account-token).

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
