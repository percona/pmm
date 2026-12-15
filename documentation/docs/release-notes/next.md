# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

- [PMM-16074](https://perconadev.atlassian.net/browse/PMM-16074): The MySQL exporter now logs collector errors caused by missing privileges at `ERROR` level instead of hiding them. On MariaDB 10.5 and later, the `pmm` user created from earlier versions of the documentation lacks the `SLAVE MONITOR` privilege, so you will see an `Error 1227` line for `slave_status` on every scrape. To fix this, run `GRANT SLAVE MONITOR ON *.* TO 'pmm'@'localhost';`. See [Create a database account for PMM](../install-pmm/install-pmm-client/connect-database/mysql/mysql.md#create-a-database-account-for-pmm). On Amazon RDS for MariaDB, where this privilege can't be granted, disable the `slave_status` collector instead. See [Amazon RDS](../install-pmm/install-pmm-client/connect-database/aws.md).

## ✅ Fixed issues

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
