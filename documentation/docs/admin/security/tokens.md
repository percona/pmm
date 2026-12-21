# PMM authentication tokens

PMM uses three kinds of token: service account tokens, enrollment tokens and client tokens. They differ in who creates them, what they can do and how long they stay valid. This page explains each of them and which one to use for common tasks, including in a High Availability (HA) deployment.

## Compare the tokens

The following table summarizes how the three tokens differ:

| | Service account token | Enrollment token | Client token |
|---|---|---|---|
| **Starts with** | `glsa_` | `pmmet_` | `pmmct_` |
| **Created by** | An Admin, in **Users and access > Service accounts** | An Admin, through the PMM API | PMM Server, when it registers a Node |
| **Can do** | Whatever the role of its service account allows: Viewer, Editor or Admin | Register new Nodes, and nothing else | Act for one Node: connect its `pmm-agent`, send its data and manage its Services |
| **Stays valid** | Until the expiry date you set, or until you revoke it | 30 minutes by default, or until it has registered the number of Nodes you set | Until the Node is unregistered or registered again |
| **Kept in** | Wherever you store it | Only where you register Nodes from | The `pmm-agent` configuration file on the client host |
| **Revoked by** | Deleting it in **Users and access > Service accounts** | Deleting it through the PMM API | Unregistering the Node |

## Service account tokens

A service account token belongs to a Grafana service account and carries the role of that account. Use one for automation that calls the PMM API: scripts, CI pipelines and integrations with other tools. Give the service account the lowest role that the automation needs.

A service account token with the **Admin** role can do everything an Admin user can, including registering Nodes again, which an enrollment token can't do. Use one for:

- replacing a Node with `pmm-admin config --force` or `PMM_AGENT_SETUP_FORCE=1`, for example after a container has lost its volume
- PMM Client sidecars that register their Node again on every start, such as the sidecars of the Percona Kubernetes operators

Because an Admin token is an administrative credential, don't leave one on client hosts or in container settings where an enrollment token does the job.

To create a service account token, see [Service accounts authentication](../../api/authentication.md).

## Enrollment tokens

An enrollment token authorizes a single operation: registering a new Node. It can't register a Node that already exists, read any data or call any other API. It expires 30 minutes after you create it unless you set another expiry, and you can limit how many Nodes it registers.

Use an enrollment token to:

- register Nodes without giving the person or the tool that registers them an Admin account, for example when an operations team rolls out PMM Client
- register PMM Client containers and Kubernetes pods, which keep the token in their environment or in a Secret, where it grants nothing once it expires

A Node uses the enrollment token only to register. Afterwards, it authenticates with its own client token. If you run PMM Client in a container, keep the `pmm-agent` configuration file on a persistent volume, so that later starts don't need to register again.

To create, list and revoke enrollment tokens, see [Registering nodes without an admin account](index.md#registering-nodes-without-an-admin-account).

## Client tokens

PMM Server issues a client token to each Node when it registers, and `pmm-agent` stores the token in its [configuration file](../../use/commands/pmm-agent.md#client-token-in-the-configuration-file). You don't create, copy or enter client tokens. PMM Client uses its token for everything it does for its Node, including the `pmm-admin` commands that you run on that host.

A client token can act only on the Node it was issued for. It can't read or change other Nodes, and it has no access to backups, server settings, dashboards or users. For the full list, see [What a client token can do](index.md#what-a-client-token-can-do).

Don't replace a client token with a service account token or with user credentials, because `pmm-agent` would then run with all the access they carry. To give a Node a new client token, [register the Node again](index.md#replacing-a-client-token).

!!! note "Nodes registered with earlier versions"
    Nodes registered with earlier versions of PMM Server hold a service account token with the **Admin** role instead of a client token. For how to replace it, see [Clients registered before this model](index.md#clients-registered-before-this-model).

## Choose a token for a task

The following table lists common tasks and the credentials they need. Admin credentials means a service account token with the **Admin** role, or the username and password of a user with the **Admin** role.

| Task | Credentials |
|------|-------------|
| Register a new Node | Enrollment token |
| Run PMM Client in Docker or Kubernetes | Enrollment token, with the `pmm-agent` configuration file on a persistent volume |
| Register an existing Node again with `--force` or `PMM_AGENT_SETUP_FORCE=1` | Admin credentials |
| Add, change or remove Services with `pmm-admin` on a registered Node | None: `pmm-admin` uses the client token of the Node |
| Add annotations with `pmm-admin annotate` | Admin credentials |
| Include PMM Server logs in `pmm-admin summary` | Admin credentials |
| Create, list or revoke enrollment tokens | Admin credentials |
| Call the PMM API from scripts or CI pipelines | Service account token with the lowest role that works |

## Tokens in an HA deployment

In an HA deployment, the PMM Server replicas share one database, so every replica accepts all three kinds of token. The `pmm-ha` Helm chart uses them as follows:

- **PMM Clients that you add**: register through the HAProxy service endpoint with an enrollment token, as with a single PMM Server. For the commands, see [Connect monitoring clients](../../install-pmm/install-HA-clustered.md#connect-monitoring-clients).
- **PMM Client pods that the chart deploys**: register with the admin password from the chart's Secret, and keep their client tokens on their own volumes.
- **PMM Client sidecars of the PostgreSQL cluster that stores PMM data**: register their Node again on every start, so they use a service account token with the **Admin** role. The chart creates that token and stores it in the `pg-pmm-secret` Secret. For how to read it, see [Manage service tokens](../../install-pmm/install-HA-clustered.md#manage-service-tokens).
