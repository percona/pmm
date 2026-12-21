# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## ⚠️ Breaking changes

- [PMM-15320](https://perconadev.atlassian.net/browse/PMM-15320): `pmm-admin summary` no longer includes PMM Server logs by default. To include them, add `--no-skip-server` and the credentials of a user with the **Admin** role in `--server-url`. For details, see [pmm-admin summary](../use/commands/pmm-admin/status.md#pmm-admin-summary).
- [PMM-15320](https://perconadev.atlassian.net/browse/PMM-15320): On nodes registered with this version, `pmm-admin annotate` needs the credentials of a user with the **Admin** role in `--server-url`, as described in [pmm-admin annotate](../use/commands/pmm-admin/config.md#pmm-admin-annotate). The PMM Client sidecar of the Percona Kubernetes operators no longer adds "Service restarted" annotations. Annotating with the node's own token is tracked in [PMM-16168](https://perconadev.atlassian.net/browse/PMM-16168).

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15320](https://perconadev.atlassian.net/browse/PMM-15320): Fixed an issue where every PMM Client held a Grafana token with the **Admin** role. PMM Server now issues each client its own token, which can act only on that client's node. To register nodes without an Admin account, use an [enrollment token](../admin/security/index.md#registering-nodes-without-an-admin-account), which can register new nodes and do nothing else. To replace the token of a client registered with an earlier version, run `pmm-admin config --force`. For details, see [How PMM Clients authenticate](../admin/security/index.md#how-pmm-clients-authenticate).

## 🔶 Known issues

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
