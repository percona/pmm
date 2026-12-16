> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

This sets up three PMM server replicas with Raft consensus, configures HAProxy for automatic load balancing, and deploys distributed databases (ClickHouse, VictoriaMetrics, PostgreSQL) via Kubernetes operators.

Before you start, make sure you understand how HA Cluster works. See [Understand HA Cluster](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/HA-clustered.md) for an overview of the architecture and how failover works.

### Understand two-step installation

PMM High Availability Cluster uses a two-step installation process that separates database operators from monitoring components. This separation simplifies upgrades and prevents cleanup issues when uninstalling.

#### Step 1: Install operators

Installs Kubernetes operators to create and manage database clusters:

- VictoriaMetrics operator
- ClickHouse operator
- PostgreSQL operator

#### Step 2: Install PMM HA

Installs monitoring infrastructure:

- **3 PMM monitoring servers** with automatic leader election using Raft consensus (one active leader, two standbys)
- **3 HAProxy load balancers** that route traffic to the active leader with automatic failover, spread across worker nodes
- **ClickHouse cluster** with 3 replicas and ClickHouse Keeper for Query Analytics storage (managed by Altinity ClickHouse Operator)
- **VictoriaMetrics cluster** for distributed metrics storage with multiple replicas (managed by VictoriaMetrics Operator)
- **PostgreSQL cluster** providing HA storage for Grafana metadata (managed by Percona PostgreSQL Operator)

To install PMM HA:

**Quickstart installation**

Get PMM HA Cluster running in 10 minutes with this simplified setup. For advanced configuration options, use the full installation option.

1. Add Percona Helm repositories:

   ```sh
   helm repo add percona https://percona.github.io/percona-helm-charts/
   helm repo update
   ```

1. Create namespace. You can use any namespace name. Replace `pmm` throughout these steps with your chosen namespace.

   ```sh
   kubectl create namespace pmm
   ```

1. Install required Kubernetes operators:

   ```sh
   helm install pmm-operators percona/pmm-ha-dependencies --namespace pmm

   # Wait for all operators to be ready (typically 2-3 minutes)
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=victoria-metrics-operator \
     -n pmm --timeout=300s
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=altinity-clickhouse-operator \
     -n pmm --timeout=300s
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=pg-operator \
     -n pmm --timeout=300s
   ```

1. Create PMM secret with your passwords:

   ```sh
   kubectl create secret generic pmm-secret \
     --from-literal=PMM_ADMIN_PASSWORD='your-secure-password' \
     --from-literal=PMM_CLICKHOUSE_USER='clickhouse_pmm' \
     --from-literal=PMM_CLICKHOUSE_PASSWORD='clickhouse-password' \
     --from-literal=PMM_HA_VM_USERNAME='victoriametrics_pmm' \
     --from-literal=PMM_HA_VM_PASSWORD='vm-password' \
     --from-literal=PG_PASSWORD='postgres-password' \
     --from-literal=GF_PASSWORD='grafana-password' \
     --namespace pmm
   ```

   Keep the single quotes so that your shell doesn’t interpret the symbols in the passwords. If a password contains a single quote, write it as `'\''`. Don’t use `${` in `PMM_ADMIN_PASSWORD`. Grafana replaces `${...}` in it, even inside single quotes.

1. Install PMM HA:

   ```sh
   helm install pmm-ha percona/pmm-ha --namespace pmm
   ```

1. Wait for deployment to complete:

   ```sh
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=pmm \
     -n pmm --timeout=600s
   ```

**Full installation**

For more control over your deployment, including custom configurations, manual operator installation, and detailed verification at each stage.

### Step 1: Add Percona Helm repositories

Add the required Helm repositories and update dependencies.

1. Add the repositories:

   ```sh
   helm repo add percona https://percona.github.io/percona-helm-charts/
   helm repo add vm https://victoriametrics.github.io/helm-charts/
   helm repo add altinity https://docs.altinity.com/helm-charts/
   helm repo update

   helm dependency update percona/pmm-ha-dependencies
   ```

1. Verify the repository was added:

   ```sh
   helm search repo percona/pmm-ha
   ```

### Step 2: Create namespace

```sh
kubectl create namespace pmm
```

You can use any namespace name. Replace `pmm` throughout these steps with your chosen namespace.

### Step 3: Install Kubernetes operators

PMM needs three operators to run on Kubernetes. You can install all of them with one command, or install them separately if you need custom configurations:

1. Choose your installation method:

   **Recommended: Single command**

   Install all three operators with one command:

   ```sh
   helm install pmm-operators percona/pmm-ha-dependencies --namespace pmm
   ```

   this installs:

   - VictoriaMetrics Operator
   - Altinity ClickHouse Operator
   - Percona PostgreSQL Operator

   **Advanced: Manual installation**

   Install operators separately for custom configurations:

   **VictoriaMetrics Operator**

   ```sh
   helm repo add vm https://victoriametrics.github.io/helm-charts/
   helm repo update
   helm install victoria-metrics-operator vm/victoria-metrics-operator \
     --namespace pmm \
     --set admissionWebhooks.enabled=true
   ```

   **ClickHouse Operator**

   ```sh
   helm repo add altinity https://helm.altinity.com
   helm repo update
   helm install clickhouse-operator altinity/altinity-clickhouse-operator \
     --namespace pmm
   ```

   **PostgreSQL Operator**

   ```sh
   helm install postgres-operator percona/pg-operator --namespace pmm
   ```

1. Wait for operators to be ready:

```sh
# VictoriaMetrics Operator
kubectl wait --for=condition=ready pod \
  -l app.kubernetes.io/name=victoria-metrics-operator \
  -n pmm --timeout=300s

# ClickHouse Operator
kubectl wait --for=condition=ready pod \
  -l app.kubernetes.io/name=altinity-clickhouse-operator \
  -n pmm --timeout=300s

# PostgreSQL Operator
kubectl wait --for=condition=ready pod \
  -l app.kubernetes.io/name=pg-operator \
  -n pmm --timeout=300s
```

### Step 4: Create PMM credentials secret

The `secret.create` parameter is set to `false` by default in the Helm chart. You must create the `pmm-secret` manually before installing PMM HA.

This prevents Helm from overwriting your secrets during upgrades and keeps sensitive credentials out of your `values.yaml` file.

**Using kubectl (recommended)**

```sh
kubectl create secret generic pmm-secret \
  --from-literal=PMM_ADMIN_PASSWORD='your-secure-password' \
  --from-literal=PMM_CLICKHOUSE_USER='clickhouse_pmm' \
  --from-literal=PMM_CLICKHOUSE_PASSWORD='your-clickhouse-password' \
  --from-literal=PMM_HA_VM_USERNAME='victoriametrics_pmm' \
  --from-literal=PMM_HA_VM_PASSWORD='your-vm-password' \
  --from-literal=PG_PASSWORD='your-postgres-password' \
  --from-literal=GF_PASSWORD='your-grafana-password' \
  --namespace pmm
```

Keep the single quotes so that your shell doesn’t interpret the symbols in the passwords. If a password contains a single quote, write it as `'\''`. Don’t use `${` in `PMM_ADMIN_PASSWORD`. Grafana replaces `${...}` in it, even inside single quotes.

**Using YAML file**

If you prefer to manage the secret as a file, create `pmm-secret.yaml`:

1. Create `pmm-secret.yaml`:

   ```yaml
   apiVersion: v1
   kind: Secret
   metadata:
     name: pmm-secret
     namespace: pmm
   type: Opaque
   stringData:
     PMM_ADMIN_PASSWORD: "your-secure-password"
     PMM_CLICKHOUSE_USER: "clickhouse_pmm"
     PMM_CLICKHOUSE_PASSWORD: "your-clickhouse-password"
     PMM_HA_VM_USERNAME: "victoriametrics_pmm"
     PMM_HA_VM_PASSWORD: "your-vm-password"
     PG_PASSWORD: "your-postgres-password"
     GF_PASSWORD: "your-grafana-password"
   ```

   Don’t use `${` in `PMM_ADMIN_PASSWORD`. Grafana replaces `${...}` in it.

1. Apply it:

   ```sh
   kubectl apply -f pmm-secret.yaml
   ```

### Step 5: Install PMM HA

**Default installation**

```sh
helm install pmm-ha percona/pmm-ha --namespace pmm
```

**Custom configuration**

Use custom configuration when you need to adjust resource limits, storage sizes, replica counts, or service types beyond the defaults.

This approach gives you full control over your PMM HA deployment settings.

1. Create a `values.yaml` file:

   ```yaml
     # Example custom values
     replicas: 3  # Number of PMM server replicas

     haproxy:
       service:
         type: LoadBalancer  # Change to LoadBalancer for external access

     storage:
       size: 100Gi  # Adjust storage size as needed

     pmmResources:
       requests:
         cpu: "2"
         memory: "4Gi"
       limits:
         cpu: "4"
         memory: "8Gi"
   ```

1. Install with custom values:

   ```sh
   helm install pmm-ha percona/pmm-ha --namespace pmm -f values.yaml
   ```

### Step 6: Verify installation

```sh
  # Check PMM server pods
  kubectl get pods -l app.kubernetes.io/name=pmm -n pmm

  # Check HAProxy pods
  kubectl get pods -l app.kubernetes.io/name=haproxy -n pmm

  # Check operator-managed resources
  kubectl get vmcluster,postgrescluster,clickhouseinstallation -n pmm

  # Wait for all PMM pods to be ready
  kubectl wait --for=condition=ready pod \
    -l app.kubernetes.io/name=pmm \
    -n pmm --timeout=600s
```

**OpenShift installation**

Install PMM HA Cluster on a [supported OpenShift version](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/HA-clustered.md#check-if-your-platform-is-supported), including ROSA with hosted control planes. These steps address OpenShift-specific requirements: pod security contexts (`restricted-v2` SCC), HAProxy port binding, and node exporter configuration.

1. Add Percona Helm repositories:

   ```sh
   helm repo add percona https://percona.github.io/percona-helm-charts/
   helm repo update
   ```

1. Create a project. You can use any project name. Replace `pmm` throughout these steps with your chosen name.

   ```sh
   oc new-project pmm
   ```

1. Install required operators. On OpenShift, the operators chart needs its own values file:

   Create `values-operators-openshift.yaml`:

   ```yaml
   # restricted-v2 assigns user IDs from the project's range, so do not request fixed ones.
   altinity-clickhouse-operator:
     operator:
       image:
         registry: docker.io
       containerSecurityContext:
         runAsUser: null
     metrics:
       image:
         registry: docker.io
       containerSecurityContext:
         runAsUser: null
     crdHook:
       image:
         repository: docker.io/alpine/kubectl
       podSecurityContext:
         runAsUser: null

   victoria-metrics-operator:
     image:
       registry: docker.io
     env:
       - name: VM_CONFIG_RELOADER_IMAGE
         value: docker.io/victoriametrics/operator:config-reloader-v0.74.1
       - name: VM_VMAGENTDEFAULT_IMAGE
         value: docker.io/victoriametrics/vmagent
       - name: VM_VMAUTHDEFAULT_IMAGE
         value: docker.io/victoriametrics/vmauth
       - name: VM_VMALERTDEFAULT_IMAGE
         value: docker.io/victoriametrics/vmalert
     podSecurityContext:
       runAsUser: null
       fsGroup: null
   ```

   Install the operators and wait for them to be ready:

   ```sh
   helm install pmm-operators percona/pmm-ha-dependencies --namespace pmm \
     -f values-operators-openshift.yaml

   # Wait for all operators to be ready (typically 2-3 minutes)
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=victoria-metrics-operator \
     -n pmm --timeout=300s
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=altinity-clickhouse-operator \
     -n pmm --timeout=300s
   kubectl wait --for=condition=ready pod \
     -l app.kubernetes.io/name=pg-operator \
     -n pmm --timeout=300s
   ```

1. Create PMM secret with your passwords:

   ```sh
   kubectl create secret generic pmm-secret \
     --from-literal=PMM_ADMIN_PASSWORD='your-secure-password' \
     --from-literal=PMM_CLICKHOUSE_USER='clickhouse_pmm' \
     --from-literal=PMM_CLICKHOUSE_PASSWORD='clickhouse-password' \
     --from-literal=PMM_HA_VM_USERNAME='victoriametrics_pmm' \
     --from-literal=PMM_HA_VM_PASSWORD='vm-password' \
     --from-literal=PG_PASSWORD='postgres-password' \
     --from-literal=GF_PASSWORD='grafana-password' \
     --namespace pmm
   ```

   Keep the single quotes so that your shell doesn’t interpret the symbols in the passwords. If a password contains a single quote, write it as `'\''`. Don’t use `${` in `PMM_ADMIN_PASSWORD`. Grafana replaces `${...}` in it, even inside single quotes.

   The chart creates a separate read-only ClickHouse user for the Grafana data source and stores its credentials in the `pmm-ha-clickhouse-datasource` secret. You don’t need to add them to `pmm-secret`. To set them yourself, use the `clickhouse.datasource.user` and `clickhouse.datasource.password` Helm values.

1. Create `values-openshift.yaml` with the required OpenShift settings:

   ```yaml
   # restricted-v2 assigns user and group IDs from the project's range. Don't request fixed ones.
   # openshift: true covers PMM Server and PMM Client; the other components are unpinned below.
   openshift: true

   kube-state-metrics:
     securityContext:
       enabled: false

   # restricted-v2 doesn't allow hostNetwork, hostPID or hostPath, so the bundled node exporter
   # can't run. Scrape OpenShift's own node exporter in openshift-monitoring instead.
   prometheus-node-exporter:
     enabled: false
   nodeExporter:
     mode: openshift

   # restricted-v2 drops NET_BIND_SERVICE, so HAProxy can't bind 443. Expose it with a Route.
   haproxy:
     containerPorts:
       https: 8443
     podSecurityContext:
       runAsUser: null

   # The PostgreSQL PMM sidecar dials 443 unless the port is set.
   pg-db:
     pmm:
       serverHost: pmm-ha-haproxy:8443
       containerSecurityContext:
         runAsUser: null

   clickhouse:
     podSecurityContext:
       runAsUser: null
       runAsGroup: null
       fsGroup: null
     keeper:
       podSecurityContext:
         runAsUser: null
         runAsGroup: null
         fsGroup: null

   jobs:
     podSecurityContext:
       runAsUser: null

   centralBackupStorage:
     tools:
       podSecurityContext:
         runAsUser: null
         fsGroup: null

   victoriaMetrics:
     useStrictSecurity: false
   ```

1. Install PMM HA:

   ```sh
   helm install pmm-ha percona/pmm-ha --namespace pmm -f values-openshift.yaml
   ```

1. Verify installation:

   ```sh
   kubectl rollout status statefulset/pmm-ha -n pmm --timeout=900s

   kubectl get pods -l app.kubernetes.io/component=pmm-server -n pmm
   kubectl get pods -l app.kubernetes.io/name=haproxy -n pmm
   kubectl get vmcluster,postgrescluster,clickhouseinstallation -n pmm
   ```

## Install PMM HA into multiple namespaces

You can run more than one PMM HA Cluster on the same Kubernetes cluster, for example a disaster recovery target or an isolated test instance next to production. Each instance runs in its own namespace, with its own PMM Server replicas, databases, and PMM UI.

To use a second instance as a disaster recovery target, see [Restore into another namespace](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/backup-restore-HA-clustered.md#restore-into-another-namespace). It requires copying the source’s `pmm-secret` before you install.

### Requirements for each additional instance

The operators you installed in [Step 1](#step-1-install-operators) watch all namespaces, so install them only once per cluster. Don’t install the `pmm-ha-dependencies` chart again in the new namespace. The second installation fails with an `invalid ownership metadata` error.

Each additional instance needs:

- **Its own namespace**: Some PMM HA resources have fixed names, such as `pmm-ha-haproxy` and `monitoring-service`. Two instances in the same namespace conflict, whatever their release names are.
- **A unique Helm release name**: The chart creates cluster-wide roles named after the release, so two instances can’t share a release name, even in different namespaces. The name doesn’t need to contain `pmm-ha`.
- **Its own `pmm-secret`**: Create it in the new namespace before you install.
- **Node exporter disabled**: The bundled node exporter uses host port 9100, so only one instance per cluster can run it. Disable it on every additional instance.

Upgrade the operators first if you installed PMM HA before PMM 3.10.0

In earlier versions, the PostgreSQL and ClickHouse operators watch only their own namespace. If you install a second instance before upgrading them, its PostgreSQL and ClickHouse clusters are never created, and the PMM pods stay in `Init:1/2` indefinitely.

### Upgrade the operators

To upgrade the operators:

1. Find the release name of your operators installation, usually `pmm-operators`:

   ```sh
   helm list --namespace pmm
   ```

1. Upgrade it:

   ```sh
   helm upgrade pmm-operators percona/pmm-ha-dependencies --namespace pmm
   ```

1. Wait for the new operator pods to roll out:

   ```sh
   kubectl rollout status deployment -l app.kubernetes.io/name=pg-operator -n pmm --timeout=300s
   kubectl rollout status deployment -l app.kubernetes.io/name=altinity-clickhouse-operator -n pmm --timeout=300s
   kubectl rollout status deployment -l app.kubernetes.io/name=victoria-metrics-operator -n pmm --timeout=300s
   ```

### Install an additional instance

This example installs a second instance with the release name `pmm-dr` in the `pmm-dr` namespace.

1. Create the namespace:

   ```sh
   kubectl create namespace pmm-dr
   ```

1. Create the `pmm-secret` in the new namespace, the same way as for your first instance. Replace `--namespace pmm` with `--namespace pmm-dr`.

1. Install PMM HA with a unique release name and the node exporter disabled:

   ```sh
   helm install pmm-dr percona/pmm-ha --namespace pmm-dr \
     --set prometheus-node-exporter.enabled=false \
     --set kube-state-metrics.enabled=false
   ```

   Disabling `kube-state-metrics` is optional. Keep it if you want Kubernetes object metrics in this instance.

   On OpenShift, install with the same `values-openshift.yaml` file as your first instance. It already disables the bundled node exporter and uses the OpenShift one, so every instance collects node metrics.

1. Verify the installation:

   ```sh
   kubectl get pods -n pmm-dr
   kubectl get vmcluster,postgrescluster,clickhouseinstallation -n pmm-dr
   ```

### What each instance monitors

Each instance collects only from its own namespace. If you disable a monitoring component on an instance, that instance doesn’t collect those metrics, and it doesn’t reuse them from the first instance. Basic node and container metrics are still collected on every instance.

Namespaces are not a security boundary

Each instance can read Kubernetes Secrets across the whole cluster, and each copy of `kube-state-metrics` sees the whole cluster. Don’t use separate namespaces to isolate PMM HA instances between untrusted teams.

## Access PMM after installation

### Access via port-forward

For immediate testing:

1. Create a port-forward to the HAProxy service:

   **Kubernetes (EKS)**

   ```sh
   kubectl port-forward -n pmm svc/pmm-ha-haproxy 8443:443
   ```

   **OpenShift**

   ```sh
   kubectl port-forward -n pmm svc/pmm-ha-haproxy 8443:8443
   ```

1. Open `https://localhost:8443` in your browser.

1. Log in with the default credentials: `admin`/value from `PMM_ADMIN_PASSWORD` in your secret.

### Use service endpoints

PMM HA exposes multiple service endpoints for different purposes. For all external connections to PMM (including PMM Clients, web browsers, API calls, and Percona Operators) always use **`pmm-ha-haproxy`**.

This load balancer automatically routes traffic to the active PMM leader and handles failover transparently.

| Service              | Description                                                                                                                                             | Port                           | Use for                                                                         |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------ | ------------------------------------------------------------------------------- |
| `pmm-ha-haproxy`     | HAProxy load balancer with automatic failover                                                                                                           | 443 (HTTPS), 8443 on OpenShift | **All external access**: PMM Clients, web browser, API calls, Percona Operators |
| `monitoring-service` | Headless service for direct PMM pod access. **Do not use for external connections** as it bypasses HAProxy and can cause failures during leader changes | 8443 (HTTPS)                   | Internal cluster communication only                                             |

#### Access database components (advanced)

For direct database access or troubleshooting, PMM HA also exposes:

| Component       | Service Name                | Port                       | Purpose                        |
| --------------- | --------------------------- | -------------------------- | ------------------------------ |
| ClickHouse      | `clickhouse-[release-name]` | 8123 (HTTP), 9000 (Native) | Direct QAN database access     |
| VictoriaMetrics | `vmstorage-[release-name]`  | 8482                       | Direct metrics storage access  |
| PostgreSQL      | `[release]-pg-db-[cluster]` | 5432                       | Direct Grafana database access |

## Configure PMM HA

### Configure external access

HAProxy is only accessible within the Kubernetes cluster by default, which is recommended for security.

To enable external access when required, choose the configuration that matches your environment:

**ClusterIP (Default)**

**Best for**: Internal cluster access only (recommended for security)

ClusterIP makes PMM accessible only within the Kubernetes cluster. This is the default setting and requires no configuration changes.

**Option 1: Access from within the cluster**

Use this DNS endpoint from any pod in the cluster:

```text
https://pmm-ha-haproxy.pmm.svc.cluster.local:443
```

**Option 2: Port-forward for local testing**

Access PMM from your local machine for testing or administration:

1. Create a port-forward to the HAProxy service:

   ```sh
   kubectl port-forward -n pmm svc/pmm-ha-haproxy 8443:443
   ```

1. Open `https://localhost:8443` in your browser.

1. Leave the port-forward running while you access PMM. Press `Ctrl+C` to stop.

**Amazon EKS**

**Best for**: AWS deployments requiring external access

1. Create a `values.yaml` file with AWS-specific annotations:

   ```yaml
   haproxy:
     service:
       type: LoadBalancer
       annotations:
         service.beta.kubernetes.io/aws-load-balancer-type: "nlb"
         service.beta.kubernetes.io/aws-load-balancer-scheme: "internal"  # or "internet-facing"
   ```

1. Apply the configuration:

   ```sh
   helm upgrade pmm-ha percona/pmm-ha --namespace pmm -f values.yaml
   ```

1. Get the load balancer endpoint:

   ```sh
   kubectl get svc pmm-ha-haproxy -n pmm
   ```

   Look for the `EXTERNAL-IP` column and connect via `https://<EXTERNAL-IP>:443`.

AWS best practices

- Use Network Load Balancer (NLB) for better performance and lower latency
- Use `internal` scheme for VPC-only access to keep PMM private
- Allocate Elastic IPs in advance for stable public addresses

**Google Cloud GKE**

**Best for**: GCP deployments requiring external access

**Optional: Reserve a static IP address**

1. Reserve a static IP in your region:

   ```sh
   gcloud compute addresses create pmm-ip --region=us-central1
   ```

1. Get the IP address:

   ```sh
   gcloud compute addresses describe pmm-ip \
     --region=us-central1 \
     --format="value(address)"
   ```

**Configure and deploy**

1. Create a `values.yaml` file:

   ```yaml
   haproxy:
     service:
       type: LoadBalancer
       loadBalancerIP: "35.x.x.x"  # Optional: use reserved IP
       annotations:
         networking.gke.io/load-balancer-type: "Internal"  # Remove for public access
   ```

1. Apply the configuration:

   ```sh
   helm upgrade pmm-ha percona/pmm-ha --namespace pmm -f values.yaml
   ```

1. Get the load balancer endpoint:

   ```sh
   kubectl get svc pmm-ha-haproxy -n pmm
   ```

GCP best practices

- Reserve static IPs in advance to maintain consistent access endpoints
- Use internal load balancer for VPC-only access

**Azure AKS**

**Best for**: Azure deployments requiring external access

**Optional: Create a static public IP**

1. Create a static IP in your AKS cluster’s resource group:

   ```sh
   az network public-ip create \
     --resource-group MC_myResourceGroup_myAKSCluster_eastus \
     --name pmmPublicIP \
     --sku Standard \
     --allocation-method static
   ```

1. Get the IP address:

   ```sh
   az network public-ip show \
     --resource-group MC_myResourceGroup_myAKSCluster_eastus \
     --name pmmPublicIP \
     --query ipAddress \
     --output tsv
   ```

**Configure and deploy**

1. Create a `values.yaml` file:

   ```yaml
   haproxy:
     service:
       type: LoadBalancer
       loadBalancerIP: "20.x.x.x"  # Optional: use reserved IP
       annotations:
         service.beta.kubernetes.io/azure-load-balancer-internal: "true"  # Remove for public
   ```

1. Apply the configuration:

   ```sh
   helm upgrade pmm-ha percona/pmm-ha --namespace pmm -f values.yaml
   ```

1. Get the load balancer endpoint:

   ```sh
   kubectl get svc pmm-ha-haproxy -n pmm
   ```

Azure best practices

- Create public IPs in the AKS cluster’s infrastructure resource group (MC\_\*)
- Use Standard SKU for production workloads

**On-Premise (MetalLB)**

**Best for**: Bare-metal and on-premise Kubernetes clusters

**Prerequisites**

1. Install MetalLB in your cluster:

   ```sh
   kubectl apply -f https://raw.githubusercontent.com/metallb/metallb/v0.13.12/config/manifests/metallb-native.yaml
   ```

1. Create an IP address pool configuration file (`metallb-pool.yaml`):

   ```yaml
   apiVersion: metallb.io/v1beta1
   kind: IPAddressPool
   metadata:
     name: production-pool
     namespace: metallb-system
   spec:
     addresses:
     - 192.168.1.100-192.168.1.110
   ```

1. Apply the IP pool configuration:

   ```sh
   kubectl apply -f metallb-pool.yaml
   ```

**Configure and deploy PMM**

1. Create a `values.yaml` file:

   ```yaml
   haproxy:
     service:
       type: LoadBalancer
       loadBalancerIP: "192.168.1.100"
       annotations:
         metallb.universe.tf/address-pool: "production-pool"
   ```

1. Apply the configuration:

   ```sh
   helm upgrade pmm-ha percona/pmm-ha --namespace pmm -f values.yaml
   ```

1. Verify the load balancer endpoint:

   ```sh
   kubectl get svc pmm-ha-haproxy -n pmm
   ```

MetalLB best practices

- Pre-allocate IP ranges that don’t conflict with DHCP
- Use Layer 2 mode for simplicity or BGP mode for advanced routing

**NodePort**

**Best for**: Testing environments or when LoadBalancer is unavailable

NodePort exposes PMM on a static port on each cluster node.

1. Create a `values.yaml` file:

   ```yaml
   haproxy:
     service:
       type: NodePort
   ```

1. Apply the configuration:

   ```sh
   helm upgrade pmm-ha percona/pmm-ha \
     --namespace pmm \
     -f values.yaml
   ```

1. Get the assigned NodePort number:

   ```sh
   kubectl get svc pmm-ha-haproxy -n pmm \
     -o jsonpath='{.spec.ports[0].nodePort}'
   ```

1. Access PMM using any node IP and the NodePort:

   ```text
   https://<any-node-ip>:<nodeport>
   ```

NodePort limitations

- Ports are typically in the range 30000-32767
- You must manage firewall rules to allow access to this port
- Consider using a cloud-specific LoadBalancer for production

**OpenShift**

**Best for**: OpenShift deployments

On OpenShift, expose PMM HA externally using an OpenShift Route. Do not use the chart’s `ingress.enabled` setting — it targets `monitoring-service` directly and bypasses HAProxy, losing leader routing.

HAProxy listens on port 8443 on OpenShift (set in `values-openshift.yaml`). The Route passes TLS through to HAProxy.

1. Create a `pmm-ha-route.yaml` file:

   ```yaml
   apiVersion: route.openshift.io/v1
   kind: Route
   metadata:
     name: pmm-ha
     namespace: pmm
   spec:
     to:
       kind: Service
       name: pmm-ha-haproxy
     port:
       targetPort: 8443
     tls:
       termination: passthrough
   ```

1. Apply the Route:

   ```sh
   kubectl apply -f pmm-ha-route.yaml
   ```

1. Get the Route hostname:

   ```sh
   kubectl get route pmm-ha -n pmm -o jsonpath='{.status.ingress[0].host}'
   ```

1. Access PMM at `https://<route-hostname>`.

### Set up custom SSL certificates

PMM ships with self-signed SSL certificates. For production, provide your own certificates:

```yaml
certs:
  name: pmm-certs
  files:
    certificate.crt: |
      -----BEGIN CERTIFICATE-----
      ... your certificate ...
      -----END CERTIFICATE-----
    certificate.key: |
      -----BEGIN PRIVATE KEY-----
      ... your private key ...
      -----END PRIVATE KEY-----
    ca-certs.pem: |
      -----BEGIN CERTIFICATE-----
      ... your CA certificate ...
      -----END CERTIFICATE-----
    dhparam.pem: |
      -----BEGIN DH PARAMETERS-----
      ... your DH parameters ...
      -----END DH PARAMETERS-----
```

### Manage the encryption key

PMM encrypts the credentials it stores for monitored services. All replicas share one PostgreSQL database and must use the **same** encryption key. A replica with a different key cannot decrypt credentials written by the others, and PMM stops monitoring those services.

The chart generates and manages the key for you, storing it in a Kubernetes secret named `pg-encryption-key`. Upgrades and rescaling reuse the same key automatically.

#### Back up the key

Back up the key after installation. Without it, PMM can’t decrypt stored credentials after a restore. The file holds the key in plain text, so store it as securely as the secret itself:

```sh
kubectl get secret pg-encryption-key -n pmm -o jsonpath='{.data.key}' | base64 -d > pmm-encryption.key
```

#### Reinstall against existing data

When reinstalling against existing PostgreSQL data, the encryption key must stay the same. PMM cannot decrypt credentials that were encrypted with a different key. The `pg-encryption-key` secret survives `helm uninstall` and is preserved on reinstall.

If you manually delete it, a fresh install generates a new key and the replicas refuse to start. Restore the key from your backup before reinstalling:

```sh
kubectl create secret generic pg-encryption-key -n pmm --from-file=key=pmm-encryption.key
```

If you already reinstalled without restoring the key, run these commands in order:

```sh
kubectl delete secret pg-encryption-key -n pmm
kubectl create secret generic pg-encryption-key -n pmm --from-file=key=pmm-encryption.key
kubectl delete pod -l app.kubernetes.io/name=pmm -n pmm
```

#### Use your own key

To use your own key instead of the one the chart generates, create the secret before installing the chart:

1. Generate the key:

   ```sh
   docker run --rm --entrypoint /usr/sbin/pmm-encryption-rotation percona/pmm-server:3 --generate-key > pmm-encryption.key
   ```

1. Create the secret:

   ```sh
   kubectl create secret generic pg-encryption-key -n pmm --from-file=key=pmm-encryption.key
   ```

1. Install the chart. It detects the existing secret and uses your key.

Key rotation is not supported for the HA Helm chart yet. The replicas read the key from a read-only secret, which the rotation tool cannot replace. See [PMM data encryption](https://docs.percona.com/percona-monitoring-and-management/3/admin/security/data_encryption.md) for the key format.

### Configure storage

PMM HA stores data in distributed databases, not on the PMM server pods themselves. To increase storage capacity, configure the ClickHouse and VictoriaMetrics clusters.

#### ClickHouse storage (Query Analytics data)

```yaml
clickhouse:
  storage:
    size: 100Gi  # Increase for longer QAN retention
    storageClassName: "fast-ssd"
```

#### VictoriaMetrics storage (metrics data)

```yaml
victoriaMetrics:
  vmstorage:
    storage:
      size: 100Gi  # Increase for longer metrics retention
      storageClassName: "fast-ssd"
```

#### Example: Combined storage configuration

```yaml
clickhouse:
  storage:
    size: 200Gi
    storageClassName: "fast-ssd"

victoriaMetrics:
  vmstorage:
    storage:
      size: 200Gi
      storageClassName: "fast-ssd"
```

Apply the configuration:

```sh
helm upgrade pmm-ha percona/pmm-ha --namespace pmm -f values.yaml
```

Storage sizing

- **ClickHouse**: Scales with Query Analytics volume and retention period
- **VictoriaMetrics**: Scales with number of monitored services and metrics retention

See [Plan your resources](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/HA-clustered.md#plan-your-resources) for sizing guidelines.

### Set resource limits

Configure resource requests and limits for PMM server pods:

```yaml
pmmResources:
  requests:
    cpu: "2"
    memory: "4Gi"
  limits:
    cpu: "4"
    memory: "8Gi"
```

### Customize environment variables

PMM HA uses environment variables to control its behavior. Some are pre-configured by the Helm chart and should stay as they are. Others you can adjust to match your requirements.

#### Pre-configured HA variables

The Helm chart sets these variables automatically. They control how the replicas find each other, elect a leader, and connect to the shared databases.

Leave these values unchanged, as modifying them can break the cluster:

```yaml
pmmEnv:
  PMM_ENABLE_UPDATES: "0"                   # Disables checks for newer versions. Upgrade with Helm to keep all replicas in sync
  PMM_HA_ENABLE: "1"                        # Enable HA clustering
  PMM_HA_GOSSIP_PORT: "9096"                # Gossip protocol port
  PMM_HA_RAFT_PORT: "9097"                  # Raft consensus port
  PMM_HA_GRAFANA_GOSSIP_PORT: "9094"        # Grafana gossip port
  PMM_DISABLE_BUILTIN_CLICKHOUSE: "1"       # Disables the ClickHouse inside the pmm-server pod so PMM uses the HA cluster. Does not enable external databases
  PMM_DISABLE_BUILTIN_POSTGRES: "1"         # Disables the PostgreSQL inside the pmm-server pod so PMM uses the HA cluster. Does not enable external databases
  PMM_CLICKHOUSE_IS_CLUSTER: "1"            # Enable ClickHouse clustering
```

#### External databases are not supported

PMM HA comes with its own ClickHouse, VictoriaMetrics, and PostgreSQL. They run as separate pods, but they belong to the PMM deployment: the Helm chart sets them up and keeps them running for you.

You can’t swap these databases for ones you run yourself, like an existing ClickHouse cluster or RDS. The chart controls where PMM connects, and that can’t be changed.

If you’re used to standalone PMM, note that `PMM_DISABLE_BUILTIN_CLICKHOUSE` and `PMM_DISABLE_BUILTIN_POSTGRES` work differently here. In standalone, they let you switch to your own database. In HA, they’re part of the internal setup and must stay set to `1`.

#### Built-in alert rules

When the cluster first starts, PMM adds ten alert rules and turns them on: six that warn you about [problems in the cluster](https://docs.percona.com/percona-monitoring-and-management/3/alert/templates_list.md#pmm_ha_alerts), such as a missing leader or a volume running out of space, and four that warn you when one of [PMM’s own components](https://docs.percona.com/percona-monitoring-and-management/3/alert/templates_list.md#pmm_component_alerts) stops responding. To receive notifications, configure a [contact point](https://docs.percona.com/percona-monitoring-and-management/3/alert/contact_points.md).

If you don’t want some of these rules, set the variable for that group to `"false"` in `pmmEnv` before you install. You can turn off one group or both:

```yaml
pmmEnv:
  PMM_ENABLE_HA_ALERTS: "false"          # skip the High Availability rules
  PMM_ENABLE_COMPONENT_ALERTS: "false"   # skip the PMM component rules
```

To change the rules or turn them off later, see [Manage the built-in alert rules](https://docs.percona.com/percona-monitoring-and-management/3/alert/built_in_alerts.md).

#### Adjust data retention and other settings

Set the data retention period with the chart’s `dataRetentionDays` value, in whole days. It applies to both metrics and Query Analytics data, and the default is 30 days. Choose a period that matches your compliance requirements and storage capacity:

```yaml
dataRetentionDays: 90
```

To change the period later, update `values.yaml` and run `helm upgrade`. In HA, you can’t change it under **Configuration > Settings > Advanced Settings**, where the field is read-only. Don’t set `PMM_DATA_RETENTION` in `pmmEnv`: the chart derives it from `dataRetentionDays` and fails the install or upgrade if you set it.

If you shorten the period, PMM deletes the older data, and you can’t recover it.

To check the period a replica is using, search its log:

```sh
kubectl exec -n pmm pmm-ha-0 -c pmm-ha -- grep 'Data retention' /srv/logs/pmm-managed.log | tail -1
```

To set other PMM environment variables, add them to `pmmEnv`. For all available variables, see [PMM environment variables](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-pmm-server/deployment-options/docker/env_var.md).

### Review Helm parameters reference

| Parameter                                | Description                                                                     | Default                 |
| ---------------------------------------- | ------------------------------------------------------------------------------- | ----------------------- |
| `replicas`                               | Number of PMM server replicas                                                   | `3`                     |
| `image.repository`                       | PMM server image repository                                                     | `percona/pmm-server`    |
| `image.tag`                              | PMM server image tag                                                            | The chart’s app version |
| `image.pullPolicy`                       | Image pull policy                                                               | `IfNotPresent`          |
| `secret.create`                          | Create secret automatically                                                     | `false`                 |
| `secret.name`                            | Name of the PMM secret                                                          | `pmm-secret`            |
| `storage.size`                           | PVC size                                                                        | `40Gi`                  |
| `storage.storageClassName`               | Storage class name                                                              | `""`                    |
| `maxReplicas`                            | Number of HAProxy `server-template` slots, which caps `replicas`. At most `100` | `10`                    |
| `haproxy.replicaCount`                   | Number of HAProxy replicas                                                      | `3`                     |
| `haproxy.service.type`                   | HAProxy service type                                                            | `ClusterIP`             |
| `clickhouse.cluster.replicas`            | ClickHouse replicas                                                             | `3`                     |
| `clickhouse.keeper.replicasCount`        | ClickHouse Keeper replicas. Note the `s` in `replicasCount`                     | `3`                     |
| `victoriaMetrics.vmstorage.replicaCount` | VictoriaMetrics storage replicas                                                | `3`                     |
| `victoriaMetrics.vmselect.replicaCount`  | VictoriaMetrics select replicas                                                 | `2`                     |
| `victoriaMetrics.vminsert.replicaCount`  | VictoriaMetrics insert replicas                                                 | `2`                     |
| `pg-db.enabled`                          | Enable PostgreSQL cluster                                                       | `true`                  |
| `pg-db.pmm.enabled`                      | Enable automatic PMM monitoring of PostgreSQL                                   | `true`                  |

For a complete list of parameters, see the [values.yaml file](https://github.com/percona/percona-helm-charts/blob/main/charts/pmm-ha/values.yaml).

## Use and maintain PMM HA

### Connect monitoring clients

To connect a PMM client to the HA cluster, use the HAProxy service endpoint:

```sh
# From within the Kubernetes cluster
pmm-admin config \
  --server-url=https://admin:your-password@pmm-ha-haproxy:443 \
  --server-insecure-tls

# Using service token (recommended for automation)
pmm-admin config \
  --server-url=https://service_token:your-token@pmm-ha-haproxy:443 \
  --server-insecure-tls
```

### Monitor PostgreSQL databases

To add PostgreSQL monitoring to PMM HA, see [Deploy a PMM client](https://docs.percona.com/percona-operator-for-postgresql/latest/monitoring.html#deploy-a-pmm-client) in the Percona PostgreSQL Operator documentation.

When configuring, use `pmm-ha-haproxy.pmm.svc.cluster.local` as the PMM server hostname.

### Manage service tokens

To retrieve the auto-generated PostgreSQL monitoring token:

```sh
kubectl get secret pg-pmm-secret -n pmm \
  -o jsonpath='{.data.PMM_SERVER_TOKEN}' | base64 -d
```

To create additional service tokens manually, see the [PMM documentation on service accounts](https://docs.percona.com/percona-monitoring-and-management/api/authentication.html).

### Monitor HA features

#### Monitor cluster health

Use the **PMM HA Health Overview** dashboard to monitor your entire HA deployment from a single view.

This dashboard shows alive versus expected instance counts, active or primary nodes, replication health, and real-time status for PMM, PostgreSQL, ClickHouse, VictoriaMetrics, and HAProxy.

Access the dashboard from **PMM HA > Overview** in the main menu, or from **All Dashboards > Browse all dashboards > PMM Health > PMM HA Health Overview**.

The dashboard helps you quickly identify component failures, resource constraints, and stability issues across your high-availability infrastructure.

For detailed information about each panel and what to check, see the [PMM HA Health Overview dashboard reference](https://docs.percona.com/percona-monitoring-and-management/3/reference/dashboards/dashboard-ha-health-overview.md).

#### Identify the health status

To quickly check whether all your PMM Server nodes are responding, look at the badge next to **PMM HA** in the side menu:

*Image: PMM HA Status badge*

The badge shows the overall health of your cluster, based on how many nodes respond:

- **Healthy** indicates all nodes are in “alive” status and functioning normally
- **Degraded** means approximately one-third of your nodes are not responding
- **Critical** warns that two-thirds of your nodes are unavailable
- **Down** signals that all nodes have failed to respond

#### Check HA roles in Inventory

After a failover or an upgrade, check the PMM Server nodes in **Inventory** to see which node is the current leader and make sure every node is running:

1. Go to **PMM HA > Identify Nodes**.

1. In the **Node Name** column, check the badge next to each node name:

   *Image: Leader and Follower badges in the Inventory node list*

   - **Leader**: the node that serves the PMM UI and API, and runs cluster-wide tasks such as Advisor checks and scheduled backups
   - **Follower**: a standby node that can become the leader if the current leader fails

1. In the **Status** column, check that every node shows **Up**.

#### Get alerted about cluster problems

The **PMM HA** badge in the side menu and the **PMM HA > Overview** dashboard show the state of the cluster right now, but they don’t notify you when that state changes. To get notified when the cluster has no leader, splits, keeps switching leaders, loses a node, or is one node away from stopping, configure a [contact point](https://docs.percona.com/percona-monitoring-and-management/3/alert/contact_points.md). The [built-in alert rules](#built-in-alert-rules) that check for these problems are already turned on.

### Back up your deployment

Backups are turned off by default. To back up PMM HA to S3-compatible storage or a shared volume, and restore it in place or into another namespace, see [Back up and restore PMM HA Cluster](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/backup-restore-HA-clustered.md).

### Scale your deployment

#### Supported scaling range

| Component         | Value                             | Supported range                                                                 | Enforced by the chart                         |
| ----------------- | --------------------------------- | ------------------------------------------------------------------------------- | --------------------------------------------- |
| PMM Server        | `replicas`                        | An odd number from `1` to `maxReplicas`. QA certifies `3`, the default, and `5` | Yes, the chart refuses to render other values |
| HAProxy           | `haproxy.replicaCount`            | `1` or more. Up to the number of worker nodes, each replica gets its own node   | No, extra replicas share a node               |
| ClickHouse        | `clickhouse.cluster.replicas`     | `3`, the default, or more. You can scale up                                     | No                                            |
| ClickHouse Keeper | `clickhouse.keeper.replicasCount` | An odd number from `1` to `9`. The default is `3`                               | Yes, the chart refuses to render other values |
| VictoriaMetrics   | `victoriaMetrics.*.replicaCount`  | The defaults, or more for larger fleets. Scale up only                          | No                                            |

`replicas` controls availability, not capacity. More PMM Server replicas let the cluster survive more failures at the same time, but they don’t let you monitor more nodes. To monitor a larger fleet, give the components more CPU, memory and storage instead.

Each limit in the table is explained under [Limitations](#limitations).

#### Keep your existing values when you scale

`helm upgrade` with `--set` and no values flag rebuilds the release from the chart defaults plus that one `--set`. Every other value that you set at install time is reverted. For example, a `LoadBalancer` service goes back to `ClusterIP`, and scaling HAProxy resets `replicas` to `3`.

To avoid this, the commands on this page:

- pass `--reuse-values`. If all your settings are in a values file, change the count there and pass `-f values.yaml` instead.
- pin `--version` to the chart you already run. Without it, `percona/pmm-ha` resolves to the newest chart in the repository, so scaling also upgrades the chart. The `CHART` column of `helm list --namespace pmm` shows your version, for example `pmm-ha-1.8.0`.

#### Scale PMM server replicas

The PMM Server, PMM Client and PostgreSQL nodes that the chart creates are managed through Helm, not through the PMM UI. While a node’s pmm-agent is connected, you can’t delete it or its pmm-agent from the **Inventory** page, because this would remove its services without stopping the pod. Use `helm upgrade` to add or remove replicas instead.

When you scale PMM HA up or down, **every PMM pod that remains is recreated**. The chart builds the `PMM_HA_PEERS` environment variable from the replica count, so a new count changes it on every pod. Scaling down deletes the surplus pods, highest ordinal first, and recreates the rest. Scaling up adds the new pods and recreates the existing ones.

What to expect:

- PMM is briefly unavailable while the pods are recreated, typically for less than a minute per pod.
- HAProxy routes only to the Raft leader, and follows it to another pod when the leader’s pod is recreated.
- No data is lost, because it’s stored in the distributed databases.
- PMM removes the Nodes of removed replicas from **Inventory > Nodes** once the remaining pods restart, unless it [keeps a stale Node](#check-for-stale-nodes-after-scaling-down).

To scale PMM server replicas:

```sh
helm upgrade pmm-ha percona/pmm-ha \
  --namespace pmm \
  --version <chart-version> \
  --reuse-values \
  --set replicas=5
```

#### Check for stale Nodes after scaling down

The cleanup runs on each replica at startup, so its log messages appear on whichever pod restarted first. PMM logs a warning with `component=ha` and keeps a Node when:

- the Node still monitors services, for example a remote instance that was added from that replica. Remove those services, add them again from a running replica, and the next restart removes the Node.
- an entry in `PMM_HA_PEERS` has no readable node name, for example a bare IP address.
- `PMM_HA_PEERS` names no peers at all, or doesn’t list the pod doing the cleanup. Both contradict the peer list that the chart generates, so PMM reports them as a failure to look for stale Nodes.

To see what PMM skipped:

```sh
kubectl exec <pmm-pod> -n pmm -c pmm-ha -- grep -i "stale HA node" /srv/logs/pmm-managed.log
```

#### Scale HAProxy replicas

```sh
helm upgrade pmm-ha percona/pmm-ha \
  --namespace pmm \
  --version <chart-version> \
  --reuse-values \
  --set haproxy.replicaCount=5
```

#### Scale database components

**ClickHouse**

```sh
helm upgrade pmm-ha percona/pmm-ha \
  --namespace pmm \
  --version <chart-version> \
  --reuse-values \
  --set clickhouse.cluster.replicas=5
```

**VictoriaMetrics**

```sh
helm upgrade pmm-ha percona/pmm-ha \
  --namespace pmm \
  --version <chart-version> \
  --reuse-values \
  --set victoriaMetrics.vmselect.replicaCount=3 \
  --set victoriaMetrics.vminsert.replicaCount=3 \
  --set victoriaMetrics.vmstorage.replicaCount=5
```

**PostgreSQL**

PostgreSQL scaling is managed through the Percona PostgreSQL Operator. See the [Operator documentation](https://docs.percona.com/percona-operator-for-postgresql/) for details.

#### Pre-pull images before scaling

PMM images are several GB. Before you upgrade or scale, pre-pull the images on all nodes to avoid timeouts:

```sh
# Get list of nodes
kubectl get nodes

# For each node, pre-pull the image, for example on node1
kubectl debug node/node1 -it --image=percona/pmm-server:3.10.0  # use the tag your chart deploys
```

### Monitor cluster health

To check the health of your PMM HA deployment:

```sh
# Check all PMM HA resources
kubectl get all -l app.kubernetes.io/instance=pmm-ha -n pmm

# Check PMM server pods
kubectl get pods -l app.kubernetes.io/name=pmm -n pmm

# Check HAProxy pods
kubectl get pods -l app.kubernetes.io/name=haproxy -n pmm

# Check ClickHouse cluster
kubectl get clickhouseinstallation -n pmm
kubectl get pods -l clickhouse.altinity.com/app=chop -n pmm

# Check VictoriaMetrics cluster
kubectl get vmcluster,vmagent,vmauth -n pmm

# Check PostgreSQL cluster
kubectl get postgrescluster -n pmm
kubectl get pods -l postgres-operator.crunchydata.com/cluster -n pmm

# View PMM server logs
kubectl logs -l app.kubernetes.io/name=pmm -n pmm --tail=100

# View HAProxy logs
kubectl logs -l app.kubernetes.io/name=haproxy -n pmm --tail=100
```

### Query HA status via API

For programmatic access to cluster status and node information, PMM HA provides REST API endpoints. These endpoints let you integrate HA monitoring into automation scripts, monitoring dashboards, or alerting systems.

Available endpoints:

- `GET /v1/ha/status`: Check if PMM is running in HA mode
- `GET /v1/ha/nodes`: Get cluster node information with roles and availability

For complete endpoint documentation, request/response examples, and integration patterns, see the [HA status API reference](https://percona-pmm.readme.io/reference/release-notes-3-6-0).

### Modify your PMM HA deployment

Use Helm upgrades to modify settings like resource limits, replica counts, or storage sizes. Each pod restarts sequentially, with a brief interruption when the active leader pod restarts and a new leader is elected. To upgrade to a newer PMM release, [upgrade PMM HA Cluster using Helm](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/upgrade_helm_ha.md). Upgrading HA clusters is not supported before PMM 3.10.0 and `percona/pmm-ha` chart 1.8.0.

**Modify specific settings**

Change individual settings using command-line flags.

1. Update the setting you want to change:

   ```sh
   # Example: Increase PMM server replicas
   helm upgrade pmm-ha percona/pmm-ha \
     --namespace pmm \
     --set replicas=5
   ```

   Common modifications:

   ```sh
   # Increase HAProxy replicas
   --set haproxy.replicaCount=5

   # Adjust resource limits
   --set pmmResources.limits.cpu="8" \
   --set pmmResources.limits.memory="16Gi"

   # Change storage size
   --set storage.size=200Gi
   ```

1. Monitor the rollout:

   ```sh
     kubectl rollout status statefulset pmm-ha -n pmm
   ```

**Update with values file**

Modify multiple settings using a values file.

1. Edit your `values.yaml` file with the changes you need:

   ```yaml
     replicas: 5

     haproxy:
       replicaCount: 5

     pmmResources:
       limits:
         cpu: "8"
         memory: "16Gi"
   ```

1. Apply your changes:

   ```sh
     helm upgrade pmm-ha percona/pmm-ha \
       --namespace pmm \
       -f values.yaml
   ```

1. Monitor the rollout:

   ```sh
     kubectl rollout status statefulset pmm-ha -n pmm
   ```

Keep your values file

Save your `values.yaml` file for future updates. This ensures consistent configuration across modifications.

#### Roll back configuration changes

If a configuration change causes issues, roll back to a previous release:

1. List available revisions:

   ```sh
   helm history pmm-ha -n pmm
   ```

1. Roll back to a specific revision:

   ```sh
   helm rollback pmm-ha <revision-number> -n pmm
   ```

For example, to roll back to revision 2:

```sh
helm rollback pmm-ha 2 -n pmm
```

This restores your previous Helm release configuration, reverting any settings changes you made.

## Limitations

Plan around these limits when you run PMM HA. Each scaling limitation says whether it is intended behavior or a current gap.

### Scaling limitations

#### Scaling down to a single replica

*Current gap.* Before you scale down to a single PMM replica, check that the Raft leader is on `pmm-ha-0`. Kubernetes StatefulSets remove pods highest ordinal first, so scaling from 3 to 1 removes `pmm-ha-2` and `pmm-ha-1`. If the leader is on one of them, PMM can become unreachable.

To check which pod is the leader, run this loop. Only the leader answers `200`:

```sh
for i in 0 1 2; do
  printf 'pmm-ha-%s: ' "$i"
  kubectl exec pmm-ha-$i -n pmm -c pmm-ha -- \
    curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8080/v1/server/leaderHealthCheck
done
```

Pod names follow the StatefulSet, so they are `pmm-ha-N` for a release installed as `pmm-ha`. Scale down only after you’ve confirmed that `pmm-ha-0` is the leader.

Even then, expect PMM to be unavailable for about a minute. Scaling changes `PMM_HA_PEERS`, so the upgrade also recreates `pmm-ha-0`, which is by then the only PMM Server.

#### HAProxy replicas beyond the worker node count share a node

*Intended behavior.* HAProxy pods use a soft topology spread on `kubernetes.io/hostname`. Each replica gets its own node while there are enough worker nodes. Extra replicas are scheduled next to an existing one instead of staying `Pending`. They add throughput, not fault tolerance, because they share a failure domain with another replica.

The PostgreSQL instances and pgBouncer still use required anti-affinity, so each of their replicas needs its own worker node. Replicas beyond the node count stay `Pending` indefinitely, and Helm still reports the upgrade as successful.

#### Even replica counts are rejected

*Intended behavior.* Raft elects a leader by majority vote. An even number of PMM servers needs more votes to elect a leader, but survives no more failures: `replicas=4` tolerates one loss, exactly like `replicas=3`. With `replicas=2`, a single pod restart stops the cluster.

The chart rejects even values with an error rather than deploying them. `clickhouse.keeper.replicasCount` is also a Raft ensemble, and the chart checks it the same way.

#### Raising `maxReplicas` requires an HAProxy restart

*Intended behavior.* `replicas` can’t exceed `maxReplicas`, which defaults to `10` and can be at most `100`. HAProxy has only `maxReplicas` slots for PMM pods and fills them in arbitrary order, so a pod left without a slot is invisible to it. If the Raft leader lands on that pod, every backend is down and PMM returns `503`. So the chart rejects this combination.

The chart doesn’t restart the HAProxy pods when `maxReplicas` changes. Changing `replicas` alone needs no restart. When you raise `maxReplicas`, set a pod annotation of your own to the new value in the same upgrade, so HAProxy restarts and picks up the new slots:

```sh
helm upgrade pmm-ha percona/pmm-ha --namespace pmm \
  --version <chart-version> \
  --reuse-values \
  --set maxReplicas=20 \
  --set-string 'haproxy.podAnnotations.pmm\.percona\.com/max-replicas=20'
```

Don’t use `pmm.percona.com/config-version` for this. The chart raises that annotation itself when a release changes the HAProxy configuration. A value that you set is kept by later upgrades that reuse your values, and overrides those raises, so HAProxy would no longer restart on later chart upgrades.

`kubectl rollout restart` also works, but a GitOps controller such as Argo CD or Flux removes its annotation on the next sync and rolls the pods a second time.

#### VictoriaMetrics storage cannot be scaled down

*Current gap.* Metrics are split across the `vmstorage` pods, and removing a pod doesn’t move its data elsewhere. If you lower `victoriaMetrics.vmstorage.replicaCount`, the metrics on the removed pods become unreadable. Scale `vmstorage` up only.

### VictoriaMetrics limitations

PMM HA Cluster doesn’t support the following VictoriaMetrics Enterprise features:

- **Prometheus data imports**: you can’t import existing Prometheus data files.
- **Metrics downsampling**: PMM doesn’t automatically reduce the resolution of older metrics.

If you rely on either feature, plan for it before you deploy PMM HA Cluster. For details, see [Check if your metrics workflows are supported](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/HA-clustered.md#check-if-your-metrics-workflows-are-supported).

## Uninstall PMM HA

When uninstalling PMM HA, make sure to follow this exact order. Uninstalling out of sequence leaves orphaned resources that cannot be auto-cleaned.

### Step 1: Remove PMM HA deployment

```sh
helm uninstall pmm-ha --namespace pmm
```

### Step 2: Wait for operator cleanup

Operators automatically remove managed resources. Wait for completion:

```sh
# Wait for VictoriaMetrics resources
kubectl wait --for=delete vmcluster \
  -l app.kubernetes.io/instance=pmm-ha \
  -n pmm --timeout=300s

# Wait for PostgreSQL resources
kubectl wait --for=delete postgrescluster \
  -l app.kubernetes.io/instance=pmm-ha \
  -n pmm --timeout=300s

# Wait for ClickHouse resources
kubectl wait --for=delete clickhouseinstallation \
  -l app.kubernetes.io/instance=pmm-ha \
  -n pmm --timeout=300s
```

If wait times out, check status:

```sh
kubectl get vmcluster,postgrescluster,clickhouseinstallation -n pmm
```

### Step 3: Remove operators

Based on how you installed the operators:

**Installed via pmm-ha-dependencies chart**

```sh
helm uninstall pmm-operators --namespace pmm
```

**Installed manually**

```sh
helm uninstall victoria-metrics-operator --namespace pmm
helm uninstall clickhouse-operator --namespace pmm
helm uninstall postgres-operator --namespace pmm
```

#### Step 4: (Optional) Delete CRDs

CRDs are cluster-wide. This deletes **all** resources of these types in **all** namespaces. Only proceed if you’re removing these operators entirely from the cluster:

```sh
# Verify no other resources exist first
kubectl get vmcluster,postgrescluster,clickhouseinstallation --all-namespaces

# If clear, delete CRDs
kubectl delete $(kubectl get crds -o name | grep victoriametrics)
kubectl delete $(kubectl get crds -o name | grep clickhouse)
kubectl delete $(kubectl get crds -o name | grep -E "(postgres-operator|perconapg)")
```

### Step 5: (Optional) Delete data

Permanent data loss

This irreversibly deletes all monitoring history, QAN data, dashboards, and configurations.

Choose one option:

```sh
# Option A: Delete all PVCs in the namespace
kubectl get pvc -n pmm  # Review first
# WARNING: This deletes ALL PVCs in the pmm namespace, not just PMM HA
kubectl delete pvc -n pmm --all
```

The encryption key secret survives `helm uninstall`. Delete it only together with the data it encrypts:

```sh
kubectl delete secret pg-encryption-key -n pmm
```

### Verify complete removal

After uninstalling, verify all resources are removed:

```sh
# Check for remaining PMM resources
kubectl get all -n pmm

# Check for remaining CRDs (if you deleted them)
kubectl get crds | grep -E "(victoriametrics|clickhouse|postgres-operator|perconapg)"

# Check for remaining PVCs
kubectl get pvc -n pmm
```

## Get help

- [PMM Community Forums](https://per.co.na/PMM3_forums)
- [Contact Percona Support](https://www.percona.com/services/support)
- [Report bugs or technical issues](https://perconadev.atlassian.net/jira/software/c/projects/PMM/issues/)

## Next steps

When a new PMM release is available, [upgrade PMM HA Cluster using Helm](https://docs.percona.com/percona-monitoring-and-management/3/pmm-upgrade/upgrade_helm_ha.md). Upgrading HA clusters is not supported before PMM 3.10.0 and `percona/pmm-ha` chart 1.8.0.
