# PMM Build and Packaging Guidelines

> **Parent guide**: [AGENTS.md](../AGENTS.md) — product overview, architecture, domain model, global conventions

The `/build` directory contains everything needed to build, package, and distribute PMM Server and PMM Client as Docker images, RPM/DEB packages, and cloud machine images (AMI).

## Architecture

### Build Artifacts

| Artifact | Format | Source |
|----------|--------|--------|
| PMM Server Docker image | Docker (EL9) | `docker/server/Dockerfile.el9` |
| PMM Client Docker image | Docker (EL9) | `docker/client/Dockerfile.el9` |
| PMM Server binaries | Plain binaries/assets | `scripts/build-server-binaries` |
| PMM Client RPM | RPM (EL9) | `packages/rpm/client/pmm-client.spec` |
| PMM Client DEB | DEB | `packages/deb/` |
| PMM Server AMI | AWS AMI | `packer/pmm.json` |
| PMM Server Linux installer | Self-extracting bash script (RHEL 9 family, Debian, Ubuntu; amd64, arm64) | `installer/`, `scripts/build-installer` |

### Build Pipeline

PMM Server components are built as plain binaries and static assets — they are
not packaged as RPMs because they are only ever shipped inside the server
Docker image. PMM Client components keep RPM/DEB packaging for
distribution to client hosts.

```
Server: Source code (Go, TypeScript)
  → Binary compilation (scripts/build-server-binaries)
    → Docker image build (docker/server/)
      → Machine image build (packer/)

Client: Source code (Go)
  → Binary compilation (scripts/build-client-binary → tarball)
    → RPM/DEB packaging (packages/)
    → Docker image build (docker/client/)
```

## Linux Installer

`installer/` builds a self-extracting script that installs PMM Server on a host without container support. `scripts/build-installer` packs `installer/stub.sh` (the bash header), the Go installer program (`installer/*.go`, stdlib and logrus only), PMM Server and PMM Client from the existing build outputs, and the third-party components staged by `installer/cmd/stage` (PostgreSQL, ClickHouse, nginx and Supervisor downloaded from their yum repositories and PyPI at the versions pinned in the Ansible roles, plus the EL9 libraries Debian and Ubuntu lack). Staging needs network access, `rpm2cpio` and `cpio`, not Docker. Nothing is downloaded at install time.

- The installer reuses `docker/server/entrypoint.sh` and the files under `ansible/roles/*/files` instead of copying their content, so a change to them reaches both distributions. `installer/config.go` lists the role files it installs; `TestRoleFilesExist` fails when one is renamed.
- It runs the entrypoint from a systemd unit as the `pmm` user, with Supervisor, as in the container. Keep the path assumptions (`/srv`, `/usr/sbin`, `/opt/ansible`) in step with the image.
- Add a library to the bundle through `installer/cmd/stage`, not through a host package, when its soname or version differs between distributions.
- PMM Extensions (amd64 only) is the unpacked `percona/pmm-extensions` image, which `installer/cmd/stage` downloads from Docker Hub without Docker and the installer runs in a systemd chroot (`installer/extensions.go`). Its tag defaults to the PMM version; set `EXTENSIONS_TAG` to a published tag, or to `none`. The server side reuses `PMM_ENABLE_EXTENSIONS` and the `extensions` and `postgres` role scripts.
- Test with a systemd container per supported distribution; a unit test cannot catch a missing library or an unresolved symbol.

## Ansible Roles

### Server Provisioning Roles

| Role | Purpose |
|------|---------|
| `clickhouse` | Install and configure ClickHouse for QAN |
| `grafana` | Install Grafana, provision datasources and dashboards |
| `nginx` | Configure Nginx as reverse proxy (SSL termination, routing) |
| `postgres` | Install and configure PostgreSQL for pmm-managed |
| `extensions` | PMM Extensions side-car integration helpers copied into the image and invoked from the entrypoint (no `tasks/`); publishes the side-car's secrets when `PMM_ENABLE_EXTENSIONS` is set |
| `supervisord` | Configure Supervisord for process management |
| `initialization` | PMM Server first-run setup |
| `pmm-images` | Image metadata and version info |

### Cloud-Specific Roles

In `build/packer/ansible/roles/`, except `init-admin-password-ami`.

| Role | Purpose |
|------|---------|
| `cloud-node` | Cloud VM preparation |
| `lvm-init` | LVM storage setup for persistent data |
| `init-admin-password-ami` | Set admin password from EC2 instance ID |
| `ami` | AMI-specific customization |

## Packer Templates

### PMM Server Images (`packer/pmm.json`)

Builds machine images:
- **amazon-ebs** — AWS AMI

### Make Targets

```bash
make pmm-ami              # Build AWS AMI
make rpmbuild-el9         # Build RPM build environment image
```

## Patterns and Conventions

### Do
- Use Ansible roles for server provisioning — they're the single source of truth for PMM Server setup
- Keep Dockerfiles minimal — delegate to Ansible for complex provisioning
- Use multi-stage Docker builds where appropriate
- Keep client RPM/DEB specs in sync with actual binary and config file paths
- Test image builds in CI before merging

### Don't
- Don't hardcode versions in Dockerfiles — use build args
- Don't modify Ansible roles without testing the full image build
- Don't add secrets or credentials to build scripts or Dockerfiles
- Don't change install paths in `scripts/server/*` — supervisord, nginx and the entrypoint expect them at runtime
- Keep a server component's version pins in its own `scripts/server/<component>` recipe — they are part of its build cache key

## Key Files to Reference

- `build/docker/server/Dockerfile.el9` — PMM Server Docker image definition
- `build/docker/server/entrypoint.sh` — Server container entrypoint
- `build/ansible/pmm-docker/main.yml` — Docker provisioning playbook
- `build/ansible/roles/` — All Ansible roles for server components
- `build/scripts/build-server-binaries` — Server component binary builds (driver: container, S3 cache)
- `build/scripts/server/` — One build recipe per server component
- `build/installer/` and `build/scripts/build-installer` — Linux installer script
- `build/scripts/build-pmm-local` — Build a PMM Server Docker image from source on a Linux host, without Jenkins
- `build/packer/pmm.json` — Machine image definitions
- `build/scripts/` — Build scripts for all artifact types
