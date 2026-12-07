# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-15182](https://perconadev.atlassian.net/browse/PMM-15182): Removed vmalert from PMM Server. It ran alert rules for Integrated Alerting, which PMM Alerting replaced, so your alerts don't use it. vmalert also ran any Prometheus rule files you added to PMM Server, so those rules stop working after the upgrade. To keep them, [create the same alert rules](../alert/alert_rules.md) in PMM Alerting.

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
