# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15962](https://perconadev.atlassian.net/browse/PMM-15962): Fixed an issue where a running exporter or Query Analytics agent could stay **Starting** in **Inventory** and `pmm-admin list`. This happened when [`pmm-admin update`](../use/commands/pmm-admin/update.md) or [editing a service](../use/dashboard-inventory.md#edit-a-service) changed a service during an agent restart.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
