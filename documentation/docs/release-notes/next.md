# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-16131](https://perconadev.atlassian.net/browse/PMM-16131): Fixed an issue where, with [debug or trace logging](../install-pmm/install-pmm-server/deployment-options/docker/env_var.md#debugging-and-troubleshooting) turned on, `pmm-managed.log` recorded session cookies, API tokens and passwords, including the ones that your nodes connect with. PMM Server now shows these values as `***REDACTED***`. If you shared logs collected with debug or trace logging on, sign out all sessions and replace the passwords and tokens that they could contain, including [the tokens of your nodes](../use/commands/pmm-agent.md#replace-a-nodes-service-account-token).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
