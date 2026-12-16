# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

- [PMM-16089](https://perconadev.atlassian.net/browse/PMM-16089): Updated the Valkey exporter (`valkey_exporter`) in PMM Client to redis_exporter 1.100.0. This fixes the high-severity vulnerability [CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591) in the `github.com/klauspost/compress` library.

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15887](https://perconadev.atlassian.net/browse/PMM-15887): Fixed scrape timeouts and constant load on PostgreSQL instances with many databases. PMM measured the size of every database three times, once at each metrics resolution. PMM now measures database sizes only at low resolution, for the [**Top 10 Biggest Databases**](../reference/dashboards/dashboard-postgresql-instance-summary.md#top-10-biggest-databases) panel. It also skips `template0`, `template1` and the administration databases of cloud providers. PMM no longer collects the `pg_database_size_bytes` metric. If your own dashboards or alerts use it, switch them to `pg_custom_database_size_custom_bytes`. For services that an older PMM Client monitors, upgrade that PMM Client as well: until then, it keeps collecting `pg_database_size_bytes` every 10 seconds by default.

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
