> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Security advisories

Find out which vulnerabilities affect your PMM deployment and what to do. For [fixed critical vulnerabilities](#fixed-critical-vulnerabilities), upgrade PMM. For [open vulnerabilities in third-party components](#open-vulnerabilities-in-third-party-components), reduce your risk until a fix ships.

**Last updated**: PMM 3.12.0, 16 December 2026. For the vulnerabilities that each release fixes, see its [release notes](https://docs.percona.com/percona-monitoring-and-management/3/release-notes/index.md).

## Summary of advisories for PMM 3.12.0

These are the vulnerabilities that apply to PMM 3.12.0: the ones it doesn’t fix yet, and the critical ones that recent releases fixed, which you get only by upgrading:

| Vulnerability                                                                                                  | Affects                           | Status                               | What to do                     |
| -------------------------------------------------------------------------------------------------------------- | --------------------------------- | ------------------------------------ | ------------------------------ |
| [nginx HTTP/2 memory corruption](#nginx-http2-memory-corruption-cve-2026-123007-cve-2026-123633)               | PMM Server 3.10.0 and earlier     | Fixed in PMM 3.11.0                  | Upgrade PMM Server             |
| [ClickHouse remote code execution](#clickhouse-remote-code-execution-cve-2026-116366)                          | PMM HA and external ClickHouse    | Fixed in PMM 3.11.0                  | Upgrade PMM or your ClickHouse |
| [zstd decompression in Nomad](#zstd-decompression-denial-of-service-in-nomad-cve-2026-116591)                  | Nomad, if you turn it on          | Open, new in PMM 3.12.0              | Leave Nomad off                |
| [OpenFGA authorization bypass in Nomad](#openfga-authorization-bypass-in-nomad-cve-2026-137181)                | Nomad, if you turn it on          | Open, new in PMM 3.12.0              | Leave Nomad off                |
| [JSON Web Key parsing in Nomad](#json-web-key-parsing-in-nomad-cve-2026-116587)                                | Nomad, if you turn it on          | Open. Grafana is fixed in PMM 3.12.0 | Leave Nomad off                |
| [Grafana Tempo](#grafana-tempo-denial-of-service-and-information-disclosure-cve-2026-21728-and-cve-2026-28377) | Grafana, with a Tempo data source | Open                                 | Update your Tempo service      |
| [Debian packages in PMM Extensions](#debian-packages-in-the-pmm-extensions-image)                              | The PMM Extensions image          | Open                                 | Limit access to PMM Extensions |

PMM 3.12.0 also fixes the Grafana HTML parser issue, CVE-2026-78661, so it’s no longer listed. See the [3.12.0 release notes](https://docs.percona.com/percona-monitoring-and-management/3/release-notes/3.12.0.md#security).

## Fixed critical vulnerabilities

Recent releases fixed these critical vulnerabilities. If you run an earlier version, upgrade to get the fix.

### nginx HTTP/2 memory corruption ([CVE-2026-123007](https://nvd.nist.gov/vuln/detail/CVE-2026-123007), [CVE-2026-123633](https://nvd.nist.gov/vuln/detail/CVE-2026-123633))

[PMM-15947](https://perconadev.atlassian.net/browse/PMM-15947): Critical severity, fixed in PMM 3.11.0. PMM Server uses nginx for all connections to the PMM UI and API. An unauthenticated attacker who can reach PMM Server over HTTP or HTTPS could crash nginx, which makes PMM unavailable, or potentially run code on PMM Server.

#### Affected installations

All PMM Server deployments of PMM 3.10.0 and earlier. The risk depends on who can reach PMM Server over HTTP or HTTPS:

- PMM Server reachable only from trusted networks: lower risk.
- PMM Server reachable from untrusted networks or the internet: upgrade as soon as possible.

#### How to fix

Upgrade to PMM 3.11.0 or later. It includes nginx 1.30.7, which has the fixes from the [nginx security advisories](https://nginx.org/en/security_advisories.html). Earlier versions installed nginx from the Oracle Linux packages, which didn’t have these fixes yet, so PMM now installs it from the nginx.org stable repository.

How you upgrade depends on how you deploy PMM:

- PMM Server on Docker, Podman, AWS or Kubernetes: [upgrade PMM Server](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/index.md).
- PMM HA cluster on PMM 3.10.0: [upgrade the `pmm-ha` Helm chart](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/upgrade_helm_ha.md).
- PMM HA cluster on PMM 3.9.1 or earlier: you can’t upgrade this cluster, because PMM HA was a Tech Preview before PMM 3.10.0 and didn’t support upgrades. Instead, [install a new PMM HA cluster](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-HA-clustered.md) with PMM 3.11.0 or later. The new cluster starts without the monitoring data of the old one.

#### How to reduce risk

Until you upgrade, allow connections to PMM Server only from trusted networks. An attacker needs to reach PMM Server over the network to exploit these vulnerabilities.

### ClickHouse remote code execution ([CVE-2026-116366](https://nvd.nist.gov/vuln/detail/CVE-2026-116366))

[PMM-15917](https://perconadev.atlassian.net/browse/PMM-15917): Critical severity, fixed in PMM 3.11.0. An unauthenticated attacker who can reach ClickHouse Server over the network can execute arbitrary code on the server.

#### Affected installations

The risk depends on how you deploy PMM:

- **PMM Server as a single container**: Low risk. ClickHouse accepts connections only from within the container by default.
- **PMM HA**: Affected. Other pods in the cluster can reach ClickHouse. Upgrade as soon as possible.
- **PMM with an external ClickHouse**: Affected if your ClickHouse version doesn’t include the fix.

#### How to fix

Upgrade to a ClickHouse version that includes the fix. Upgrading keeps your Query Analytics data, but you can’t go back to the older ClickHouse version afterwards. To upgrade safely:

1. Back up PMM Server on [Docker](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/backup_container.md), [Podman](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/podman/backup_container_podman.md), [Helm](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/helm/backup_container_helm.md) or a [PMM HA cluster](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/backup-restore-HA-clustered.md#back-up-pmm-ha-cluster).
1. Upgrade, depending on how you deploy PMM:
   - PMM Server as a single container: [upgrade to PMM 3.11.0 or later](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/index.md), which includes ClickHouse 26.3.62.3.
   - PMM HA: [upgrade the `pmm-ha` Helm chart](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/upgrade_helm_ha.md) to version 1.9.1 or later, which installs PMM 3.11.0 or later and includes ClickHouse Altinity Stable 26.3.60.10002. The upgrade restarts the ClickHouse and ClickHouse Keeper pods one at a time, and Query Analytics keeps collecting data. Chart version 1.9.0 has the ClickHouse fix, but it installs PMM 3.10.0 unless you set `image.tag`. If you upgraded to 1.9.0, upgrade again to 1.9.1.
   - PMM with an external ClickHouse: upgrade your ClickHouse to a fixed release, such as 26.3.62.3 or a later 26.3 release. To find the fixed release for your version, check the [ClickHouse security changelog](https://clickhouse.com/docs/resources/changelogs/security-changelog).

## Open vulnerabilities in third-party components

Like most software, PMM relies on third-party components, and some vulnerabilities in them are disclosed too close to a release to fix in time. These vulnerabilities remain in third-party dependencies of PMM Server, PMM Client, and the PMM Extensions image. Percona continues to monitor upstream disclosures, reassess their impact on PMM, and remediate them in future releases.

An affected dependency in PMM doesn’t mean that its vulnerable code is reachable. Exposure depends on the features you turn on, your network access, and your deployment. Use the details for each finding to assess your own deployment.

### JSON Web Key parsing in Nomad ([CVE-2026-116587](https://nvd.nist.gov/vuln/detail/CVE-2026-116587))

#### Affected component

Nomad in PMM Server and PMM Client, with `github.com/go-jose/go-jose/v3` v3.0.5. There’s no [fixed v3 release](https://github.com/go-jose/go-jose/security/advisories/GHSA-mgcc-cww5-fp2q) yet.

#### How this affects PMM

A JSON Web Key with crafted RSA parameters can use excessive CPU while it’s parsed, even before its signature is checked. Nomad uses `go-jose` in its identity code. [Nomad](https://docs.percona.com/percona-monitoring-and-management/3/reference/nomad.md) is turned off by default.

#### What you can do

Leave Nomad turned off unless you need it. If you turn it on, allow access to it only from trusted networks.

#### Fix status

Nomad needs an upstream move away from `go-jose` v3, or a tested backport of the fix. Grafana is fixed in PMM 3.12.0.

### zstd decompression denial of service in Nomad ([CVE-2026-116591](https://nvd.nist.gov/vuln/detail/CVE-2026-116591))

#### Affected component

Nomad in PMM Server and PMM Client, with `github.com/klauspost/compress` v1.20.1. The fix is in v1.20.2.

#### How this affects PMM

Crafted zstd-compressed input can cause a denial of service if it reaches the affected decompression code. [Nomad](https://docs.percona.com/percona-monitoring-and-management/3/reference/nomad.md) is turned off by default.

#### What you can do

Leave Nomad turned off unless you need it. If you turn it on, allow access to it only from trusted networks.

#### Fix status

Nomad needs `github.com/klauspost/compress` v1.20.2 or later.

### Grafana Tempo denial of service and information disclosure ([CVE-2026-21728](https://nvd.nist.gov/vuln/detail/CVE-2026-21728) and [CVE-2026-28377](https://nvd.nist.gov/vuln/detail/CVE-2026-28377))

#### Affected component

Grafana, with `github.com/grafana/tempo` v1.5.1-0.20260427112133-525d1bab07e0.

#### How this affects PMM

Both vulnerabilities are in the Tempo backend: large queries can use unbounded memory, and the `/status/config` endpoint can expose a configured S3 encryption key. PMM doesn’t run a Tempo backend, but its Grafana includes Tempo code for the client that connects to a Tempo data source.

#### What you can do

If you connect Grafana to your own Tempo service, update it to Tempo 2.10.3 or later, which [fixes both vulnerabilities](https://grafana.com/security/security-advisories/).

#### Fix status

Grafana 12.4.16 in PMM 3.12.0 doesn’t include the fixed Tempo releases yet. Percona hasn’t yet confirmed that the affected Tempo code is absent or unreachable in PMM’s Grafana build. Until then, treat these findings as potentially affecting PMM.

### OpenFGA authorization bypass in Nomad ([CVE-2026-137181](https://nvd.nist.gov/vuln/detail/CVE-2026-137181))

#### Affected component

Nomad in PMM Server and PMM Client, with `github.com/openfga/openfga` v1.18.3. The fix is in v1.23.0.

#### How this affects PMM

In OpenFGA, request evaluation timeouts combined with query caching can grant access that should be denied. [Nomad](https://docs.percona.com/percona-monitoring-and-management/3/reference/nomad.md) is turned off by default.

#### What you can do

Leave Nomad turned off unless you need it. If you turn it on, allow access to it only from trusted networks.

#### Fix status

Nomad needs `github.com/openfga/openfga` v1.23.0 or later.

### Debian packages in the PMM Extensions image

#### Affected component

The PMM Extensions image includes Debian packages with these findings:

- **OpenSSL** `3.5.9-1~deb13u1`: [CVE-2026-107494](https://nvd.nist.gov/vuln/detail/CVE-2026-107494) and [CVE-2026-124709](https://nvd.nist.gov/vuln/detail/CVE-2026-124709), memory exhaustion in QUIC connections.
- **SQLite** `3.46.1-7+deb13u2`: [CVE-2026-119373](https://nvd.nist.gov/vuln/detail/CVE-2026-119373), [CVE-2026-119374](https://nvd.nist.gov/vuln/detail/CVE-2026-119374), and [CVE-2026-119379](https://nvd.nist.gov/vuln/detail/CVE-2026-119379), memory corruption with crafted databases, FTS5 operations, or session changesets.
- **libacl** `2.3.2-2+b1`: [CVE-2026-54369](https://nvd.nist.gov/vuln/detail/CVE-2026-54369), pathname traversal by a privileged process.
- **systemd** libraries `257.13-1~deb13u1`: [CVE-2026-16742](https://nvd.nist.gov/vuln/detail/CVE-2026-16742), privilege escalation in `systemd-homed`.
- **ncurses** `6.5+20250216-2`: [CVE-2025-69720](https://nvd.nist.gov/vuln/detail/CVE-2025-69720), buffer overflow in the `infocmp` tool.
- **zstd** `1.5.7+dfsg-1`: [CVE-2026-124851](https://nvd.nist.gov/vuln/detail/CVE-2026-124851), information disclosure when decompressing crafted data.

#### How this affects PMM

The image doesn’t include `systemd-homed` or `infocmp`, so CVE-2026-16742 and CVE-2025-69720 don’t apply to the image as shipped. If you customize the image and add either tool, reassess these findings.

PMM Extensions runs as the non-root `extensions` user by default, which limits CVE-2026-54369. The other findings need PMM Extensions to use QUIC, open untrusted SQLite databases, or decompress untrusted data, which Percona hasn’t confirmed.

#### What you can do

Allow access to PMM Extensions only from trusted users and networks.

#### Fix status

The PMM Extensions image gets the fixed packages as Debian releases them. A fixed zstd package, `1.5.7+dfsg-1+deb13u1`, is already available.

## How to reduce risk

To lower your exposure in the meantime:

- Allow access to PMM, PMM Extensions, and internal component ports only from trusted networks and users.
- Keep the number of PMM administrators small, and enforce strong authentication.
- Leave unused authentication methods, data sources, and optional services, such as Nomad and JWT authentication, turned off.
- Set resource limits on PMM containers where possible. They reduce the impact of denial-of-service issues, but don’t replace dependency updates.
