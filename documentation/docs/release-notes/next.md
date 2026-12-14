# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-15848](https://perconadev.atlassian.net/browse/PMM-15848): When PMM Extensions isn't using a setting that you saved for MongoDB operations, a warning under the setting now tells you why. PMM Extensions ignores a saved value when a later change to its deployment conflicts with it. For example, if the deployment later sets **Scan job timeout** to two hours, a saved **Consider a scan stuck after** of one hour no longer makes sense, so PMM Extensions uses its deployed value instead. Until now, nothing told you. To act on the warning, [fix or reset the saved value](../use/mongodb-operations.md#a-saved-setting-isnt-in-effect).

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
