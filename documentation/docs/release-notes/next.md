# Percona Monitoring and Management {{VERSION}}

**Release date**: TBD

Percona Monitoring and Management (PMM) is an open source solution for monitoring and managing MySQL, PostgreSQL, MongoDB, Valkey, and Redis databases, on premises or in the cloud.

## 📋 Release summary

## ✨ Release highlights

## 🔒 Security updates

## 📈 Improvements

## ✅ Fixed issues

- [PMM-15320](https://perconadev.atlassian.net/browse/PMM-15320): Fixed an issue where every PMM Client held a Grafana service account token with the **Admin** role, so a compromised client host exposed the whole PMM Server. PMM Server now issues each client its own token, which can act only on that client's node. Registering a node no longer needs Grafana, so it also works when Grafana has no local users, and an administrator can [create an enrollment token](../admin/security/index.md#registering-nodes-without-an-admin-account) that can only register nodes. Clients registered with earlier versions keep their old tokens until you register them again with `pmm-admin config --force`. `pmm-admin summary` now collects PMM Server logs only with `--no-skip-server` and the credentials of a user with the **Admin** role. For details, see [How PMM Clients authenticate](../admin/security/index.md#how-pmm-clients-authenticate).

## 🔶 Known issues

### `pmm-admin annotate` needs administrator credentials ([PMM-16168](https://perconadev.atlassian.net/browse/PMM-16168))

On a node registered with this version, `pmm-admin annotate` can't add annotations with the node's own token. Pass the credentials of a user with the **Admin** role in `--server-url`, as described in [pmm-admin annotate](../use/commands/pmm-admin/config.md#pmm-admin-annotate). In Percona Kubernetes operator deployments, the PMM Client sidecar no longer adds "Service restarted" annotations when a database restarts. Monitoring isn't affected.

## 🚀 Ready to upgrade to PMM {{VERSION}}?

- [New installation](../quickstart/quickstart.md)
- [Upgrading from PMM 3](../pmm-upgrade/index.md)
- [Upgrading from PMM 2](../pmm-upgrade/migrating_from_pmm_2.md)
