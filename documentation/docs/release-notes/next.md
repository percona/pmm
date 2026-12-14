# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

- [PMM-15683](https://perconadev.atlassian.net/browse/PMM-15683): **MongoDB > Operations > Settings** now shows the range each number field accepts, for example **A whole number from 1 to 8**, and refuses a value outside it before you save. When PMM Extensions refuses a save or reset, the page lists each reason on a readable line that names the fields it applies to by their labels, instead of raw JSON. **Period** no longer offers `seconds`: the scan schedule now takes minutes, hours or days, from 10 minutes to 1 day. If a value you saved before the upgrade is outside its new range, PMM Extensions ignores it and uses the value from the deployment's configuration, or the default. For example, a scan schedule saved in seconds goes back to every 10 minutes by default. PMM Extensions also ignores saved values that break a rule between fields. For example, **Repository timeout** and **MongoDB connect timeout** can now add up to at most half of **Scan job timeout**. To use different values, save ones that meet the new limits. For details, see [Operations for MongoDB](../use/mongodb-operations.md#change-the-scan-schedule).

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
