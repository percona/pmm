# Provide PMM Server credentials in files

Use credential files to keep PMM Server's passwords and Grafana's secret key out of the container settings, for example when a secrets manager such as Vault manages them.

PMM Server already copies the values of environment variables to files that only it can read, but the variables themselves stay visible in the container settings, for example with `docker inspect` or in the pod specification. A credential that you provide only in a file never appears there.

You can mount the file into the container yourself, or let a secrets manager agent, such as Vault Agent, render it. On Kubernetes, the `pmm` and `pmm-ha` Helm charts can mount the files for you.

## Choose the credentials to provide

Before you create the files, decide which credentials you need. For a credential that you don't provide in a file, PMM Server uses its environment variable or, without one, its default, as in earlier versions. Choose the files to provide based on your setup:

- To set the password of the `admin` user, provide `admin-password` before the first start. Grafana sets it only when it creates its database.
- If PMM Server uses an external database, for example in high availability (HA) mode, provide the four database passwords. With the built-in databases, don't provide them: PMM Server doesn't apply them to its built-in ClickHouse, so a password other than the default breaks Query Analytics (QAN).
- To set Grafana's secret key, provide `grafana-secret-key` on a new installation, or on an existing one only with the key that it already uses. Unless you set one earlier, that's Grafana's built-in default, `SW2YcwTIb9zpOOhoPsMm`. A different key makes existing data source and contact point secrets unreadable.
- If `PMM_VM_URL` points to a VictoriaMetrics that requires a password, such as an external one, provide `vm-password`, and set `PMM_VM_URL` with the username but without the password, for example `http://vmuser@victoriametrics:8428/`. In HA mode, the `pmm-ha` chart provides `vm-password` itself when you set `secret.usePasswordFiles`. Without that option, the chart builds `PMM_VM_URL` with the password from its Secret, so don't provide `vm-password` there.

PMM Server finds each credential by its file name, so name your files exactly as in the **File name** column:

| File name | What it is | File variable | Earlier environment variable |
|-----------|------------|---------------|------------------------------|
| `admin-password` | Password of the `admin` user | `PMM_ADMIN_PASSWORD_FILE` | `GF_SECURITY_ADMIN_PASSWORD`, `PMM_ADMIN_PASSWORD` |
| `grafana-secret-key` | Grafana's `[security] secret_key`, which encrypts data source and contact point secrets | `PMM_GRAFANA_SECRET_KEY_FILE` | `GF_SECURITY_SECRET_KEY` |
| `postgres-password` | Password of the PostgreSQL user of PMM Server | `PMM_POSTGRES_PASSWORD_FILE` | `PMM_POSTGRES_DBPASSWORD` |
| `grafana-db-password` | Password of the PostgreSQL user of Grafana | `PMM_GRAFANA_DB_PASSWORD_FILE` | `GF_DATABASE_PASSWORD` |
| `clickhouse-password` | Password of the ClickHouse user of PMM Server | `PMM_CLICKHOUSE_PASSWORD_FILE` | `PMM_CLICKHOUSE_PASSWORD` |
| `clickhouse-datasource-password` | Password of the read-only ClickHouse user of the Query Analytics data source | `PMM_CLICKHOUSE_DATASOURCE_PASSWORD_FILE` | `PMM_CLICKHOUSE_DATASOURCE_PASSWORD` |
| `vm-password` | Password of the VictoriaMetrics user of PMM Server, in HA mode or with an external VictoriaMetrics | `PMM_VM_PASSWORD_FILE` | The password in `PMM_VM_URL` |

## Provide the credential files

After you choose the credentials, put them in files that the PMM Server container can read. The steps depend on where PMM Server runs:

=== "PMM Server on Docker"

    To provide credentials in files:
    {.power-number}

    1. Put each credential in its own file, named as in the previous table, and make the files readable by UID 1000.
    2. Mount the directory into the container, and set `PMM_SECRETS_DIR` to it. Use a directory such as `/etc/pmm/secrets`, not `/run/pmm/secrets`, which PMM Server manages itself:

        ```sh
        docker run --detach --restart always \
          --publish 443:8443 \
          --volume pmm-data:/srv \
          --volume /path/to/pmm-secrets:/etc/pmm/secrets:ro \
          --env PMM_SECRETS_DIR=/etc/pmm/secrets \
          --name pmm-server \
          percona/pmm-server:3
        ```

        To keep one credential in another directory, set its file variable to the file's path instead, for example `--env PMM_ADMIN_PASSWORD_FILE=/path/to/admin-password`.

    3. If you provided any of these credentials as environment variables before, remove those variables. PMM Server doesn't start when it gets a credential both as a file and as an environment variable.
    4. If you switched an existing installation to files, [change the credentials](#change-a-credential) that you now provide in files, except Grafana's secret key. Credentials that PMM Server used before the switch can remain in older log files under `/srv/logs` and in backups. New credentials make those copies worthless.

=== "PMM Server on Kubernetes"

    When you install PMM Server with the `pmm` Helm chart, set `secret.usePasswordFiles` to `true`. The chart then mounts the credentials as files in `/etc/pmm/secrets` and sets the file variable of each one, so you don't set `PMM_SECRETS_DIR` yourself. The option needs the `pmm` chart released with PMM 3.12.0 or later. PMM Server must be 3.11.0 or later, or 3.12.0 or later if you provide `vm-password`.

    To provide credentials in files:
    {.power-number}

    1. Create a `values-credentials.yaml` file for the place where you keep the credentials.

        To use the Secret that the chart creates, which holds only the admin password, turn on the option:

        ```yaml
        secret:
          usePasswordFiles: true
        ```

        To use a Secret that you created, name the Secret. The chart reads the admin password from its `PMM_ADMIN_PASSWORD` key:

        ```yaml
        secret:
          create: false
          name: pmm-secret
          usePasswordFiles: true
        ```

        If the Secret holds other credentials, or uses another key name, also name the key of each credential in `secret.secretKeys`. For example, if the Secret holds Grafana's secret key under `GF_SECURITY_SECRET_KEY`:

        ```yaml
        secret:
          create: false
          name: pmm-secret
          usePasswordFiles: true
          secretKeys:
            grafanaSecretKeyKey: GF_SECURITY_SECRET_KEY
        ```

        The settings in `secret.secretKeys` are `adminPasswordKey`, `grafanaSecretKeyKey`, `postgresPasswordKey`, `grafanaDbPasswordKey`, `clickhousePasswordKey`, `clickhouseDatasourcePasswordKey` and `vmPasswordKey`, one for each row of the previous table. The chart mounts only the keys that you name. The other keys of the Secret no longer reach PMM Server as environment variables, so the chart stops when the Secret has a key that you didn't name. Map a Grafana setting that holds a secret, such as the OAuth client secret, to its key in `secret.secretKeys.grafanaSettings`, set any other setting in `pmmEnv`, or remove the key if PMM Server doesn't need it:

        ```yaml
        secret:
          create: false
          name: pmm-secret
          usePasswordFiles: true
          secretKeys:
            grafanaSettings:
              GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET: GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET
        ```

        To use files that another tool puts into the pod, such as Vault Agent Injector or a CSI volume, leave `secret.name` empty, and set the file variable of each credential to the path of its file:

        ```yaml
        secret:
          create: false
          name: ""
          usePasswordFiles: true
        pmmEnv:
          PMM_ADMIN_PASSWORD_FILE: /vault/secrets/admin-password
        ```

    2. Install PMM Server with these values. To switch an existing installation, upgrade it with these values and the values that it already uses:

        ```sh
        helm upgrade --install pmm percona/pmm -f values-credentials.yaml --namespace <namespace>
        ```

        If a setting can't work with credential files, the chart stops and names the setting to change. For example, if an earlier upgrade removed the chart's Secret, the chart asks you to set `secret.pmm_password` to the current admin password. For every setting, and every case in which the chart stops, see [Credentials as files](https://github.com/percona/percona-helm-charts/tree/main/charts/pmm#credentials-as-files) in the chart's README.

        If the same upgrade moves PMM Server from a version before 3.11.0, [check your environment variables](#check-your-environment-variables-before-you-upgrade) first.

    3. If you switched an existing installation to files, [change the credentials](#change-a-credential) that you now provide in files, except Grafana's secret key. Credentials that PMM Server used before the switch can remain in older log files under `/srv/logs`, in earlier revisions of the Helm release, and in backups. New credentials make those copies worthless.

    ??? info "With a chart version that doesn't have `secret.usePasswordFiles`"
        Mount your own Secret into the container, and set `PMM_SECRETS_DIR` to it:
        {.power-number}

        1. Create a Secret with one key for each credential, named as in the previous table:

            ```sh
            kubectl create secret generic pmm-credentials \
              --from-literal=admin-password='your_secure_password' \
              --namespace <namespace>
            ```

        2. Create a `values-credentials.yaml` file that mounts the Secret and sets `PMM_SECRETS_DIR` to it. Leave `secret.name` empty: otherwise the chart also passes the admin password from its own `pmm-secret` as `GF_SECURITY_ADMIN_PASSWORD`, and PMM Server doesn't start when it gets a credential both as a file and as an environment variable.

            ```yaml
            secret:
              create: false
              name: ""
            pmmEnv:
              PMM_SECRETS_DIR: /etc/pmm/secrets
            extraVolumes:
              - name: pmm-config
                emptyDir: {}
              - name: pmm-credentials
                secret:
                  secretName: pmm-credentials
            extraVolumeMounts:
              - name: pmm-config
                mountPath: /usr/local/percona/pmm/config
              - name: pmm-credentials
                mountPath: /etc/pmm/secrets
                readOnly: true
            ```

            Keep the `pmm-config` volume. It's part of the chart's default values, and your list replaces them.

        3. Install PMM Server with these values:

            ```sh
            helm install pmm percona/pmm -f values-credentials.yaml --namespace <namespace>
            ```

=== "PMM Server in HA mode on Kubernetes"

    When you install PMM Server with the `pmm-ha` Helm chart, set `secret.usePasswordFiles` to `true`. The chart then mounts every credential that PMM Server needs, including the database passwords and `vm-password`, from the Secrets that hold them, so you don't create or name the files yourself. The option needs PMM Server 3.12.0 or later and the `pmm-ha` chart released with it.

    To provide credentials in files:
    {.power-number}

    1. Add the option to your values file:

        ```yaml
        secret:
          usePasswordFiles: true
        ```

    2. Check `pmm-secret` for keys that the chart doesn't require, such as `GF_SECURITY_SECRET_KEY` or `GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET`. With the option, these keys no longer reach PMM Server as environment variables, so the chart stops and lists them. Name the key of Grafana's secret key in `secret.secretKeys.grafanaSecretKeyKey`. Map any other Grafana setting that holds a secret to its key in `secret.secretKeys.grafanaSettings`, for example `GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET: GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET`, and set any other setting in `pmmEnv`.
    3. Install or upgrade PMM Server with your values:

        ```sh
        helm upgrade --install pmm-ha percona/pmm-ha -f values.yaml --namespace <namespace>
        ```

        On an upgrade, the PMM Server replicas restart one at a time. For every setting, and every case in which the chart stops, see [Credentials as files](https://github.com/percona/percona-helm-charts/tree/main/charts/pmm-ha#credentials-as-files) in the chart's README.

        If the same upgrade moves PMM Server from a version before 3.11.0, [check your environment variables](#check-your-environment-variables-before-you-upgrade) first.

    4. If you switched an existing installation to files, [change the credentials](#change-a-credential) that you now provide in files, except Grafana's secret key. Credentials that PMM Server used before the switch can remain in older log files under `/srv/logs`, in earlier revisions of the Helm release, and in backups. New credentials make those copies worthless.

## Use a secrets manager on Kubernetes

With `secret.usePasswordFiles`, the Helm charts can take the credentials from a secrets manager, such as HashiCorp Vault. Some routes fill a Kubernetes Secret that the chart mounts. Others write the files into the pod, so no Kubernetes Secret holds the credentials. Choose a route based on where your credentials can be stored:

| Route | Charts | A Kubernetes Secret holds the credentials | After a credential changes in the secrets manager |
|-------|--------|-------------------------------------------|---------------------------------------------------|
| Vault Secrets Operator fills the Secret | `pmm`, `pmm-ha` | Yes | The operator restarts PMM Server if its `VaultStaticSecret` lists the PMM Server StatefulSet in `rolloutRestartTargets` |
| External Secrets Operator fills the Secret from Vault | `pmm`, `pmm-ha` | Yes | The file changes within about a minute. Restart PMM Server |
| Secrets Store CSI Driver syncs the Secret with `secretObjects` | `pmm`, `pmm-ha` | Yes | Restart PMM Server after the Secret changes |
| Secrets Store CSI Driver volume without `secretObjects` | `pmm` | No | Restart PMM Server |
| Vault Agent Injector | `pmm` | No | Restart PMM Server |

With a route that fills a Secret, name that Secret in `secret.name`, as in [Provide the credential files](#provide-the-credential-files). With a route that writes files into the pod, leave `secret.name` empty, and set the file variable of each credential in `pmmEnv`. For which credentials change through a restart, see [Change a credential](#change-a-credential).

Some routes need extra settings:

- With Vault Secrets Operator, set `transformation.excludeRaw: true` in the `VaultStaticSecret`. Otherwise the Secret also has a `_raw` key, and the chart stops because it doesn't know that key.
- With the `pmm-ha` chart, the Secret must exist before you install, and it must hold every key that the chart's other components read, under the default key names. The Secrets Store CSI Driver creates a synced Secret only while a pod mounts the CSI volume, so run such a pod before you install, and keep it running.
- With Vault Agent Injector and the `pmm` chart's default settings, the PMM Server container has no service account token, which the injector needs. With `encryptionKey.backupToSecret`, which is on by default, the chart doesn't mount the token. Provide a token volume through `extraVolumes`, and name it in the `vault.hashicorp.com/agent-service-account-token-volume-name` annotation:

    ```yaml
    {% raw %}
    secret:
      create: false
      name: ""
      usePasswordFiles: true
    pmmEnv:
      PMM_ADMIN_PASSWORD_FILE: /vault/secrets/admin-password
    podAnnotations:
      vault.hashicorp.com/agent-inject: "true"
      vault.hashicorp.com/role: <role>
      vault.hashicorp.com/agent-inject-secret-admin-password: <secret path>
      vault.hashicorp.com/agent-inject-template-admin-password: '{{- with secret "<secret path>" -}}{{ index .Data.data "admin-password" }}{{- end -}}'
      vault.hashicorp.com/agent-service-account-token-volume-name: vault-token
    extraVolumes:
      - name: pmm-config
        emptyDir: {}
      - name: vault-token
        projected:
          sources:
            - serviceAccountToken:
                path: token
                expirationSeconds: 3600
    extraVolumeMounts:
      - name: pmm-config
        mountPath: /usr/local/percona/pmm/config
    {% endraw %}
    ```

    Keep the `pmm-config` entries. They're part of the chart's default values, and your lists replace them.

### On OpenShift

`secret.usePasswordFiles` works under the `restricted-v2` security context constraint without extra settings. OpenShift assigns the pod's group, which can read the files.

To mount a Secrets Store CSI Driver volume directly into the pod, OpenShift requires a label on the CSI driver. Without it, OpenShift refuses the PMM Server pod in a namespace that isn't privileged:

```sh
oc label csidriver secrets-store.csi.k8s.io security.openshift.io/csi-ephemeral-volume-profile=restricted
```

## Change a credential

When you replace a credential after setup, change it in a way that PMM Server picks up. A changed file takes effect only when PMM Server restarts, and some credentials don't change through their file at all:

- To change a database password or the VictoriaMetrics password, update its file and restart PMM Server. PMM Server links the files at `/run/pmm/secrets/<file name>` and reads them only when it starts.
- To change the password of the `admin` user, use the PMM UI or `change-admin-password`. The `admin-password` file counts only on the first start.
- Don't change `grafana-secret-key` on an existing installation. A different key makes existing data source and contact point secrets unreadable.

On Kubernetes with `secret.usePasswordFiles`, the files come from the Secret, so update the key in the Secret instead. Then restart PMM Server with the command that the chart prints after `helm install` and `helm upgrade`, such as `kubectl rollout restart statefulset pmm --namespace <namespace>`. With the `pmm` chart and `upgrade.strategy: recreate`, a rollout restart doesn't replace the pod, so delete the pod instead, for example `kubectl delete pod pmm-0 --namespace <namespace>`.

## Check which value PMM Server uses

If a credential doesn't work as you expect, check where PMM Server takes it from. When the container starts, PMM Server uses the first of these sources that is set:
{.power-number}

1. The file that the credential's file variable points to, such as `PMM_ADMIN_PASSWORD_FILE`
2. The file with the credential's name in the `PMM_SECRETS_DIR` directory
3. The earlier environment variable, such as `GF_SECURITY_ADMIN_PASSWORD`
4. No source: the database passwords use their default values, and the admin password, Grafana's secret key and the VictoriaMetrics password stay unset, as in earlier versions

A file and an environment variable for the same credential don't follow this order: PMM Server [doesn't start](#if-pmm-server-doesnt-start).

Grafana's `GF_SECURITY_ADMIN_PASSWORD__FILE`, `GF_DATABASE_PASSWORD__FILE` and `GF_SECURITY_SECRET_KEY__FILE` have no effect, as in earlier versions. Use the file variables in the table instead.

## Check your environment variables before you upgrade

If you upgrade to PMM 3.11.0 or later from an installation that sets its credentials in environment variables, you don't have to switch to files. Your variables keep working, but starting with PMM 3.11.0, a few values behave differently. Before you upgrade, check your variables:

- Check that no database password has leading or trailing whitespace, such as a space, or a newline from a Kubernetes Secret created from a file. PMM Server doesn't start with such a password. To fix it, see [Remove whitespace from database passwords](#remove-whitespace-from-database-passwords).
- Check that the password in `PMM_VM_URL` has no leading or trailing whitespace, such as an encoded space (`%20`). Starting with PMM 3.12.0, PMM Server passes this password to VictoriaMetrics' programs in a file, which removes the whitespace. PMM Server doesn't start with such a password, and the error names the variable.
- Check whether `PMM_VM_URL` has a password but no username, such as `http://:password@victoriametrics:8428/`. VictoriaMetrics uses a password only together with a username. Starting with PMM 3.12.0, PMM Server removes such a password and logs a warning. Add the username, or remove the password.
- Check `GF_SECURITY_SECRET_KEY` for leading or trailing whitespace. If it has any, PMM Server keeps the key in the environment, where Grafana reads it as written, and logs a warning. Don't move such a key to a file: a file can't keep the whitespace, so the key would change, and existing secrets would become unreadable.
- Check the admin password for leading or trailing whitespace. PMM Server drops it and logs a warning.
- Check that `GF_SECURITY_ADMIN_PASSWORD` and `PMM_ADMIN_PASSWORD` have the same value, if you set both. If they differ, PMM Server uses `GF_SECURITY_ADMIN_PASSWORD`, the variable that Grafana read in earlier versions, and logs a warning.
- Check that every file that a variable points to with Grafana's `$__file{<path>}` exists and isn't empty. PMM Server now reads these files itself when the container starts, so it doesn't start if one is missing, unreadable or empty. Other references with Grafana's syntax, such as `${OTHER_VARIABLE}`, work as before.

### Remove whitespace from database passwords

PMM Server doesn't start if one of these database passwords has spaces or line breaks at the start or end:

- `PMM_POSTGRES_DBPASSWORD`: the PostgreSQL user of PMM Server
- `GF_DATABASE_PASSWORD`: the PostgreSQL user of Grafana
- `PMM_CLICKHOUSE_PASSWORD`: the ClickHouse user of PMM Server
- `PMM_CLICKHOUSE_DATASOURCE_PASSWORD`: the read-only ClickHouse user of the Query Analytics data source

This is because PMM Server reads these passwords from files. If you set them in environment variables, PMM Server copies them to files first. A file can't keep spaces or line breaks at the start or end, so PMM Server would log in to the database with a different password than the one the database has. Instead, PMM Server stops and its error tells you which variable to fix.

Whitespace usually gets into a password by accident. For example, an environment file can have a space after `=`, and if you create a Kubernetes Secret from a file with `kubectl create secret --from-file`, the password keeps the line break at the end of the file.

To remove the whitespace when you upgrade:
{.power-number}

1. Find the affected variables. In your current PMM Server container, run this check, which prints the name of each affected variable:

    ```sh
    docker exec pmm-server python3 -c 'import os
    for k in ("PMM_POSTGRES_DBPASSWORD", "GF_DATABASE_PASSWORD", "PMM_CLICKHOUSE_PASSWORD", "PMM_CLICKHOUSE_DATASOURCE_PASSWORD"):
        v = os.environ.get(k, "")
        if v != v.strip(): print(k)'
    ```

    With Podman, use `podman exec pmm-server` instead of `docker exec pmm-server`. On Kubernetes, use `kubectl exec <pod> --namespace <namespace> --`.

2. For each variable that the check prints, find out what else to do, depending on whether you use the built-in database or an external one:

    | Variable | Built-in database | External database |
    |----------|-------------------|-------------------|
    | `PMM_POSTGRES_DBPASSWORD` | Nothing to change. PMM Server updates the password in the database when it starts. | Change the password in PostgreSQL. |
    | `GF_DATABASE_PASSWORD` | Nothing to change if Grafana worked before the upgrade. Otherwise, remove the variable, because the built-in database accepts only the default password. | Nothing to change if Grafana worked before the upgrade. Otherwise, change the password in PostgreSQL. |
    | `PMM_CLICKHOUSE_PASSWORD` | Remove the variable, because the built-in ClickHouse accepts only the default password. | Change the password in ClickHouse. |
    | `PMM_CLICKHOUSE_DATASOURCE_PASSWORD` | Remove the variable, because the built-in ClickHouse accepts only the default password. | Change the password in ClickHouse. |

    Grafana has always ignored trailing whitespace in its password, so if Grafana worked, its database already uses the password without the whitespace.

3. If the table tells you to change the password in the database, do it right before you upgrade. From then on, the running PMM Server can't open new connections to the database.
4. Remove the whitespace where you set the variables, and upgrade PMM Server. With the `pmm` Helm chart, the variables are in `pmmEnv` or in the Secret you created. If you created the Secret with `kubectl create secret --from-file`, recreate it with `--from-literal` instead, so the password doesn't end with a line break.

If you use the `pmm-ha` Helm chart, change the passwords through the chart and its Secrets instead. In the following steps, `pmm-secret` and `pmmuser-credentials` are the default Secret names:
{.power-number}

1. Run the check with `kubectl exec`, as in the previous steps.
2. If the check prints `PMM_POSTGRES_DBPASSWORD`, remove the whitespace from the password in both Secrets. The PostgreSQL operator then changes the password in the database within seconds:

    ```sh
    kubectl patch secret pmm-secret --namespace <namespace> \
      -p '{"stringData":{"PG_PASSWORD":"<password>"}}'
    kubectl patch secret pmmuser-credentials --namespace <namespace> \
      -p '{"stringData":{"password":"<password>"},"data":{"verifier":null}}'
    ```

    If you changed `pg-db.pmmUserName`, the second Secret is named `<pmmUserName>-credentials`. If a tool manages `pmm-secret`, [change the password in that tool instead](#if-a-tool-manages-your-secrets).

3. Upgrade right away. Until the new pods run, the pods of the earlier version can't open new connections to PostgreSQL. If the check printed `PMM_CLICKHOUSE_DATASOURCE_PASSWORD`, also remove the whitespace from `clickhouse.datasource.password` in this upgrade. The chart then changes the password in ClickHouse too.

If you already upgraded and PMM Server stops right after it starts, your data is safe: PMM Server stops before it changes anything. Fix the variables as described in the previous steps, including any password change in the database, and start PMM Server again. On Kubernetes, the pod restarts in a loop: after you fix the variables, delete the pod so that it starts with the fixed values. With the `pmm-ha` chart, only the first upgraded pod does this, and the other pods keep running the earlier version until you delete it.

#### If a tool manages your Secrets

If a tool such as External Secrets Operator manages `pmm-secret`, change `PG_PASSWORD` in the tool's source instead of patching `pmm-secret`, because the tool would undo your patch. Before you upgrade, check that the tool has copied the new value to `pmm-secret`. For example, force a sync:

```sh
kubectl annotate externalsecret <name> force-sync=$(date +%s) --overwrite --namespace <namespace>
```

## Troubleshooting

If PMM Server doesn't behave as expected after you provide credentials in files, find the cause and fix it.

### If PMM Server doesn't start

If PMM Server doesn't start after you provide credentials, find the cause in the container log, and fix it:
{.power-number}

1. Check the log, for example with `docker logs pmm-server`. Each error starts with `Credentials error:` and names the affected credential, never its value.
2. Check that every file you provide exists, isn't empty and is readable by UID 1000. This includes the files that file variables point to, the files in `PMM_SECRETS_DIR`, including the targets of links, and the files in `$__file{}` references.
3. Check that `PMM_SECRETS_DIR` names a directory that exists.
4. Check that you don't provide a credential both as a file and as an environment variable. If you do, remove the variable.
5. Check that no credential variable is empty or contains only whitespace, and that neither a database password variable nor the password in `PMM_VM_URL` has leading or trailing whitespace. If one does, remove the whitespace. For a database password, follow [Remove whitespace from database passwords](#remove-whitespace-from-database-passwords).
6. Check that your files are outside `/run/pmm/secrets`, which PMM Server manages itself, and that nothing else is in that directory. Mount your credentials in another directory, such as `/etc/pmm/secrets`, and point `PMM_SECRETS_DIR` and the file variables there.
7. If you provide `vm-password`, check that `PMM_VM_URL` is set, includes the username and has no password, and that the file doesn't start with whitespace, which VictoriaMetrics' programs would read as part of the password.

On Kubernetes with `secret.usePasswordFiles`, only root and the pod's group can read the files. If the log shows `permission denied` for a file in `/etc/pmm/secrets`, keep `podSecurityContext.fsGroup` set, as it is by default in both charts, or run the container with group 0. On OpenShift, the cluster sets the group.

## Related topics

- [PMM data encryption](data_encryption.md): keep the encryption key that protects the credentials of monitored services off the data volume with `PMM_ENCRYPTION_KEY_PATH`
- [Configure environment variables for PMM Server](../../install-pmm/install-pmm-server/deployment-options/docker/env_var.md#credentials-as-files)
