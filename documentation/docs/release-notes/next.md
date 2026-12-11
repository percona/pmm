# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-16125](https://perconadev.atlassian.net/browse/PMM-16125): Fixed the **Query time distribution** bar in the [Query Analytics **Details** tab](../use/qan/panels/details.md) drawing no bar and stacking all its labels on top of each other when a query spent no time on some activities, such as InnoDB waits for a read served from the buffer pool. The bar now shows every segment and the rest of the query time as **Other**. The **Per Query Stats** column of the **Metrics** table also shows `0.00` instead of `NaN` for these metrics.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
