# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-16170](https://perconadev.atlassian.net/browse/PMM-16170): Alert rules that you create from a template now keep their last state when PMM Server can't evaluate them, instead of firing. For example, a query can time out while PMM Server is overloaded. A slow PMM Server then doesn't raise new alerts about databases that are working. Existing rules don't change. To apply this to an existing rule, edit it and set **Alert state if execution error or timeout** to **Keep Last State**. For details, see [When a rule can't be evaluated](../alert/alert_rules.md#when-a-rule-cant-be-evaluated).

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
