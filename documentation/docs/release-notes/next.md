# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15836](https://perconadev.atlassian.net/browse/PMM-15836): Fixed an issue where `pmm-admin` and [`pmm-agent`](../use/commands/pmm-agent.md) printed secrets in clear text with `--debug` or `--trace`. The output included database and agent passwords, TLS private keys, cloud secret keys, the PMM Server password and service tokens. It now shows `***` in their place. Debug output from an earlier version may still hold these secrets. A [`pmm-admin summary`](../use/commands/pmm-admin/status.md#pmm-admin-summary) archive holds them too if `pmm-agent` ran with debug logging. If you shared either, replace the passwords, keys and tokens that appeared in it.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
