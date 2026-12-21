# Run PMM Client as a Kubernetes pod

Run PMM Client as a Kubernetes pod to monitor your databases without installing software on your hosts.

This deployment approach provides:

- automatic architecture detection (x86_64/ARM64)
- consistent environment across different operating systems
- simplified setup and configuration
- [centralized configuration management](../install-pmm-server/deployment-options/docker/env_var.md#configure-vmagent-variables) via PMM Server

## Prerequisites

Before deploying PMM Client:
{.power-number}

1. Install [kubectl](https://kubernetes.io/docs/tasks/tools/install-kubectl-linux/).

2. Check [system requirements](prerequisites.md) to ensure your environment meets the minimum criteria.

3. [Install and configure PMM Server](../install-pmm-server/index.md) as you'll need its address to configure the Client. See [Configure the PMM Server address](#configure-the-pmm-server-address).

4. [Set up firewall rules](../plan-pmm-installation/network_and_firewall.md) to allow communication between PMM Client and PMM Server.

5. [Create database monitoring users](prerequisites.md#database-monitoring-requirements) with appropriate permissions for the databases you plan to monitor.

6. Use PMM Client 3.10.0 or later, otherwise you'll lose registered Services on every restart regardless of storage. This is because earlier versions re-register the Node on each container start, and PMM Server responds by removing the Node together with every Service on it.

## Installation and setup

### Configure the PMM Server address

Find the address of your PMM Server to set as `PMM_AGENT_SERVER_ADDRESS` when you deploy PMM Client in the next section. Without a working address, the Client can't register with PMM Server or send it data. How you find it depends on where PMM Server runs:

=== "PMM Server outside the cluster"

    Use its hostname or IP address and port, for example `pmm.example.com:443`.

=== "PMM Server in the same cluster"

    Find and qualify the address of PMM Server's Kubernetes Service.
    {.power-number}

    1. Find PMM Server's Service:

        ```sh
        kubectl get svc -n <namespace>
        ```

        - The standard PMM Server Helm chart names this Service `monitoring-service` by default.
        - For PMM Server in [HA mode](../install-HA-clustered.md), register against the HAProxy Service instead, for example `pmm-ha-haproxy`. The HAProxy Service routes traffic to the active PMM leader; a Service that connects directly to a PMM pod bypasses leader election and does not.

    2. Qualify the Service name with its namespace. A Service name on its own resolves only from inside its own namespace, so a Client deployed to a different namespace needs the full form:

        ```yaml
        - name: PMM_AGENT_SERVER_ADDRESS
          value: monitoring-service.pmm.svc.cluster.local:443
        ```

        An unqualified name fails before the Client even attempts a connection: it can't look up the address at all, and the pod log names the lookup rather than the connection, which reads like the wrong problem. See [the address does not resolve](#failed-to-register-pmm-agent-on-pmm-server-the-address-does-not-resolve) if you hit this.

### Deploy PMM Client

Choose your deployment approach:

- **Standalone**: Deploy PMM Client as a dedicated pod to monitor external databases
- **Sidecar**: Deploy PMM Client alongside a database in the same pod 

=== "Deploy PMM Client as a Standalone container"
    Deploy PMM Client as a StatefulSet so the pod keeps its name when it restarts. The volume preserves the identity PMM Server issued to the agent, so your monitored services survive restarts and image upgrades.

    Follow these steps to deploy PMM Client using `kubectl`:
    {.power-number}

    1. (Optional) Create a namespace for the deployment and set it as the default namespace:

        ```sh
        kubectl create namespace pmm-client-test
        kubectl config set-context --current --namespace=pmm-client-test
        ```

    2. Create a Secret to store PMM Server credentials. Use `service_token` as the username and an [enrollment token](../../admin/security/index.md#create-an-enrollment-token) as the password:

        ```sh
        kubectl create secret generic pmm-secret \
        --from-literal=PMM_AGENT_SERVER_USERNAME=service_token \
        --from-literal=PMM_AGENT_SERVER_PASSWORD=YOUR_ENROLLMENT_TOKEN
        ```

        The pod uses the token only on its first start, to register its Node. A token expires 30 minutes after you create it unless you set `expires_at`, so create it shortly before you deploy. To register with the `admin` user instead, store `admin` and its password.

    3. Create `pmm-client.yaml` to define the StatefulSet and its volume. Replace `X.X.X.X:443` with [the address of your PMM Server](#configure-the-pmm-server-address):

        ```yaml
        apiVersion: apps/v1
        kind: StatefulSet
        metadata:
          name: pmm-client
        spec:
          serviceName: pmm-client
          replicas: 1
          selector:
            matchLabels:
              app: pmm-client
          template:
            metadata:
              labels:
                app: pmm-client
            spec:
              securityContext:
                # The PMM Client image runs as this user, which has to own the volume to write to it.
                fsGroup: 1002
              containers:
                - name: pmm-client
                  image: percona/pmm-client:3
                  volumeMounts:
                    # Holds the Agent identity, so the pod keeps its Node and the Services on it.
                    - name: pmm-agent
                      mountPath: /usr/local/percona/pmm/config
                      subPath: config
                    # Holds the metrics buffered on disk while PMM Server is unreachable.
                    - name: pmm-agent
                      mountPath: /usr/local/percona/pmm/tmp
                      subPath: tmp
                  env:
                    - name: PMM_AGENT_SERVER_ADDRESS
                      value: X.X.X.X:443
                    - name: PMM_AGENT_SERVER_USERNAME
                      valueFrom:
                        secretKeyRef:
                          name: pmm-secret
                          key: PMM_AGENT_SERVER_USERNAME
                    - name: PMM_AGENT_SERVER_PASSWORD
                      valueFrom:
                        secretKeyRef:
                          name: pmm-secret
                          key: PMM_AGENT_SERVER_PASSWORD
                    - name: PMM_AGENT_SERVER_INSECURE_TLS
                      value: "1"
                    # An absolute path, so that it resolves to the mounted volume whatever the
                    # container's working directory is.
                    - name: PMM_AGENT_CONFIG_FILE
                      value: /usr/local/percona/pmm/config/pmm-agent.yaml
                    - name: PMM_AGENT_SETUP
                      value: "1"
                    - name: PMM_AGENT_SETUP_NODE_TYPE
                      value: container
                    # The pod name of a StatefulSet replica does not change when the pod restarts,
                    # which is what lets PMM Server recognise it as the same Node.
                    - name: PMM_AGENT_SETUP_NODE_NAME
                      valueFrom:
                        fieldRef:
                          fieldPath: metadata.name
          volumeClaimTemplates:
            - metadata:
                name: pmm-agent
              spec:
                accessModes:
                  - ReadWriteOnce
                resources:
                  requests:
                    storage: 2Gi
        ```

        !!! note alert alert-primary "Storage"
            The volume is claimed from your cluster's default StorageClass. Add `storageClassName` to
            the claim template to choose a different one. Keep the size above 1Gi: that is the
            on-disk queue the Client fills with metrics it cannot deliver while PMM Server is
            unreachable.

        !!! warning alert alert-warning "Security and configuration"
            - The `PMM_AGENT_SERVER_INSECURE_TLS=1` setting disables TLS certificate verification. For production environments, configure proper TLS certificates and remove this setting.
            - If disk metrics appear missing or incorrect, your container may not expose `/proc/mounts` at the default path. Add `PMM_AGENT_SETUP_PROC_MOUNTS_PATH` to the `env` section to point PMM Client to the correct location:

            ```yaml
            - name: PMM_AGENT_SETUP_PROC_MOUNTS_PATH
              value: /path/to/proc/mounts
            ```

    4. Deploy PMM Client and configure the [pmm-agent](../../use/commands/pmm-agent.md) in Setup mode to connect to PMM Server:

        ```sh
        kubectl apply -f pmm-client.yaml
        ```

    5. Check that the Node registered, and that a restart keeps it:

        ```sh
        kubectl logs pmm-client-0
        kubectl delete pod pmm-client-0
        kubectl logs pmm-client-0
        ```

        On the first start the Client registers the Node. After the restart it reports that the Node
        is registered already and keeps its identity, so any Services you added remain.

    !!! hint alert-success "Adding services automatically"
        You can set the container environment variable `PMM_AGENT_PRERUN_SCRIPT` to a shell script to automatically add services to PMM for monitoring. Because this deployment keeps the Services you add, a prerun script is only needed if you would rather declare them in the manifest than add them once. The script runs on every start of the pod, after setup. `pmm-admin add` reports a Service which exists already as an error, and a failing script stops the container, so make the script tolerate the Services it added on an earlier start, for example by appending `|| true` to each command.

=== "Deploy PMM Client as a Sidecar container"
    Deploy the database as a StatefulSet with PMM Client in the same pod. The pod keeps its name when it restarts, and the PMM Client volume preserves the identity PMM Server issued to the agent, so the Node and its Services survive restarts and image upgrades.

    Follow these steps to deploy PMM Client as a sidecar alongside MySQL using `kubectl`:
    {.power-number}

    1. (Optional) Create a namespace named `pmm-client-test` for the deployment and set it as the default namespace:

        ```sh
        kubectl create namespace pmm-client-test
        kubectl config set-context --current --namespace=pmm-client-test
        ```

    2. Create a Secret to store PMM Server credentials. Use `service_token` as the username and an [enrollment token](../../admin/security/index.md#create-an-enrollment-token) as the password:

        ```sh
        kubectl create secret generic pmm-secret \
        --from-literal=PMM_AGENT_SERVER_USERNAME=service_token \
        --from-literal=PMM_AGENT_SERVER_PASSWORD=YOUR_ENROLLMENT_TOKEN
        ```

        The pod uses the token only on its first start, to register its Node. A token expires 30 minutes after you create it unless you set `expires_at`, so create it shortly before you deploy. To register with the `admin` user instead, store `admin` and its password.

    3. Create a Secret to store the MySQL root password:

        ```sh
        kubectl create secret generic mysql-secret \
         --from-literal=MYSQL_ROOT_PASSWORD=very_secure_password
        ```

    4. Create `mysql-pmm-client.yaml` to define a StatefulSet running MySQL 9 with PMM Client as a sidecar, and the volumes of both. Replace `X.X.X.X:443` with [the address of your PMM Server](#configure-the-pmm-server-address):

        ```yaml
        apiVersion: apps/v1
        kind: StatefulSet
        metadata:
          name: mysql
        spec:
          serviceName: mysql
          replicas: 1
          selector:
            matchLabels:
              app: mysql
          template:
            metadata:
              labels:
                app: mysql
            spec:
              securityContext:
                # The PMM Client image runs as this user, which has to own its volume to write to it.
                fsGroup: 1002
                # Skips re-setting the group on every file of the database volume on each start.
                fsGroupChangePolicy: OnRootMismatch
              containers:
                - name: mysql
                  image: mysql:9
                  env:
                    - name: MYSQL_ROOT_PASSWORD
                      valueFrom:
                        secretKeyRef:
                          name: mysql-secret
                          key: MYSQL_ROOT_PASSWORD
                  ports:
                    - containerPort: 3306
                      name: mysql
                  volumeMounts:
                    - name: mysql-data
                      mountPath: /var/lib/mysql
                - name: pmm-client
                  image: percona/pmm-client:3
                  volumeMounts:
                    # Holds the Agent identity, so the pod keeps its Node and the Services on it.
                    - name: pmm-agent
                      mountPath: /usr/local/percona/pmm/config
                      subPath: config
                    # Holds the metrics buffered on disk while PMM Server is unreachable.
                    - name: pmm-agent
                      mountPath: /usr/local/percona/pmm/tmp
                      subPath: tmp
                  env:
                    - name: PMM_AGENT_SERVER_ADDRESS
                      value: X.X.X.X:443
                    - name: PMM_AGENT_SERVER_USERNAME
                      valueFrom:
                        secretKeyRef:
                          name: pmm-secret
                          key: PMM_AGENT_SERVER_USERNAME
                    - name: PMM_AGENT_SERVER_PASSWORD
                      valueFrom:
                        secretKeyRef:
                          name: pmm-secret
                          key: PMM_AGENT_SERVER_PASSWORD
                    - name: MYSQL_ROOT_PASSWORD
                      valueFrom:
                        secretKeyRef:
                          name: mysql-secret
                          key: MYSQL_ROOT_PASSWORD
                    - name: PMM_AGENT_SERVER_INSECURE_TLS
                      value: "1"
                    - name: PMM_AGENT_CONFIG_FILE
                      value: /usr/local/percona/pmm/config/pmm-agent.yaml
                    - name: PMM_AGENT_SETUP
                      value: "1"
                    - name: PMM_AGENT_SETUP_NODE_TYPE
                      value: container
                    - name: PMM_AGENT_SETUP_NODE_NAME
                      valueFrom:
                        fieldRef:
                          fieldPath: metadata.name
                    - name: PMM_AGENT_SIDECAR
                      value: "1"
                    # Adds MySQL once it accepts connections, unless an earlier start added it.
                    - name: PMM_AGENT_PRERUN_SCRIPT
                      value: |
                        pmm-admin status --wait=10s
                        pmm-admin list | grep -q '^MySQL ' || until pmm-admin add mysql --username=root --password="${MYSQL_ROOT_PASSWORD}" --query-source=perfschema; do sleep 5; done
          volumeClaimTemplates:
            - metadata:
                name: mysql-data
              spec:
                accessModes:
                  - ReadWriteOnce
                resources:
                  requests:
                    storage: 20Gi
            - metadata:
                name: pmm-agent
              spec:
                accessModes:
                  - ReadWriteOnce
                resources:
                  requests:
                    storage: 2Gi
        ```

        !!! warning alert alert-warning "Security note"
            The `PMM_AGENT_SERVER_INSECURE_TLS=1` setting disables TLS certificate verification. For production environments, configure proper TLS certificates and remove this setting.

    5. Deploy MySQL and PMM Client:

        ```sh
        kubectl apply -f mysql-pmm-client.yaml
        ```

    6. Check that the Node registered, and that a restart keeps it:

        ```sh
        kubectl logs mysql-0 -c pmm-client
        kubectl delete pod mysql-0
        kubectl logs mysql-0 -c pmm-client
        ```

        On the first start the Client registers the Node, and adds the MySQL Service once MySQL accepts connections. After the restart it reports that the Node is registered already, and the Service remains.

!!! caution "Recovering a Node after losing the volume"
    If the PMM Client volume is deleted while the Node still exists in PMM, the Client can't register that Node name again. Add `PMM_AGENT_SETUP_FORCE=1` to the `env` section of the `pmm-client` container for one start to take the name over. PMM Server then removes the old Node together with every Service on it, so remove the variable again afterwards. Taking a name over needs Admin credentials in `pmm-secret`, because PMM Server refuses it with an enrollment token.

## View your monitored node

To confirm your node is being monitored:
{.power-number}

1. Go to the main menu and select **Operating system > Overview**.

2. In the **Node Names** drop-down menu, select the node you recently registered.

3. Modify the time range to view the relevant data for your selected node.

!!! danger alert alert-danger "Danger"
    `pmm-agent.yaml` contains sensitive credentials and should not be shared.

## Troubleshooting

### Failed to register pmm-agent on PMM Server: connection refused

If you get `Failed to register pmm-agent on PMM Server: connection refused`, this typically means that the IP address is incorrect or the PMM Server is unreachable. Verify:

- The `PMM_AGENT_SERVER_ADDRESS` value is correct
- PMM Server is running and accessible
- Firewall rules allow traffic on port `443`

### Failed to register pmm-agent on PMM Server: the address does not resolve

This error means the pod cannot resolve the name set in `PMM_AGENT_SERVER_ADDRESS`:

```
Failed to register pmm-agent on PMM Server: Post "https://monitoring-service:443/v1/management/nodes": dial tcp: lookup monitoring-service on 172.20.0.10:53: server misbehaving.
```

The message ending varies (`no such host` is as common as `server misbehaving`), but `lookup` is what identifies name resolution as the cause. The usual cause is an unqualified Kubernetes Service name, which resolves only within its own namespace. Qualify the name as `<service>.<namespace>.svc.cluster.local` as described in [Configure the PMM Server address](#configure-the-pmm-server-address), then verify connectivity:

```sh
kubectl exec pmm-client-0 -- curl -sk -o /dev/null -w '%{http_code}\n' \
  https://<service>.<namespace>.svc.cluster.local:443/v1/server/readyz
```

A `200` response means PMM Server is reachable at that address. The endpoint needs no credentials, so any other response points to an address problem, not the credentials in your Secret.

### Pod stuck in Pending state

Check that the volumes were bound. Both StatefulSets claim them through volume claim templates, which name each claim after the template and the pod:

```sh
kubectl get pvc
kubectl describe pvc pmm-agent-pmm-client-0
```

A claim left `Pending` usually means the cluster has no default StorageClass. List the available classes with `kubectl get storageclass` and set `storageClassName` in the claim template.

### View PMM Client logs

```sh
# Standalone deployment
kubectl logs -l app=pmm-client

# Sidecar deployment
kubectl logs -l app=mysql -c pmm-client
```