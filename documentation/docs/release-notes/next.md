# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15837](https://perconadev.atlassian.net/browse/PMM-15837): An empty `--disable-collectors=` on `pmm-admin inventory change agent` now [clears the list of disabled collectors](../use/commands/pmm-admin/inventory.md#pmm-admin-inventory-change-agent), so the collectors you turned off run again. Before, the command reported the list as cleared, but PMM Server kept it. This needs both PMM Server and PMM Client to be upgraded. With an older PMM Server, `pmm-admin` now fails with an error that says the list was kept. In the API, send an empty `disabled_collectors` instead of an empty `disable_collectors`, which still leaves the list unchanged.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
