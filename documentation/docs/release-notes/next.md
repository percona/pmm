# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15392](https://perconadev.atlassian.net/browse/PMM-15392): Fixed an issue where `pmm-admin inventory` and the Inventory API accepted push metrics mode for agents whose pmm-agent runs on a PMM Server node, such as the `rds_exporter` of an RDS instance added through PMM Server. Metrics of these agents then silently stopped arriving. PMM Server now rejects push metrics mode for these agents with an error. The upgrade switches agents that already have it back to pull metrics mode, so their metrics arrive again. In an HA deployment, it leaves external exporters as they are: switch those with `--push-metrics=false`. See [Manage inventory with pmm-admin inventory](../use/commands/pmm-admin/inventory.md#troubleshoot-errors).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
