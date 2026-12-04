> For the complete documentation index, see [llms.txt](https://docs.percona.com/percona-monitoring-and-management/3/llms.txt).

# Troubleshoot a Kubernetes single instance

Use this page when your PMM pod is not running, not accessible, or not persisting data. If your pod is running and you’re troubleshooting dashboards, agents, or queries, the [PMM troubleshooting guide](https://docs.percona.com/percona-monitoring-and-management/3/troubleshoot/index.md) is where to start.

## Pod stuck in Pending state

**Problem**: PMM pod remains in `Pending` state.

**Solution**: Check for resource or storage issues:

```sh
# Check why pod is pending
kubectl describe pod -n monitoring -l app.kubernetes.io/name=pmm

# Check PVC status
kubectl get pvc -n monitoring

# Check available node resources
kubectl top nodes
```

Common causes:

- Insufficient CPU or memory on nodes
- PVC cannot be bound (no available PV or storage class issue)
- Node selector or affinity rules prevent scheduling

## Pod constantly restarting

**Problem**: Pod enters `CrashLoopBackOff` state.

**Solution**: Check logs for errors:

```sh
# View recent logs
kubectl logs -n monitoring -l app.kubernetes.io/name=pmm --tail=100

# View previous container logs
kubectl logs -n monitoring -l app.kubernetes.io/name=pmm --previous
```

Common causes:

- Corrupted data volume (check PV)
- Insufficient memory (increase limits)
- Configuration errors (check environment variables)

## Pod restarts after you add your own certificates

**Problem**: In PMM 3.8.0 to 3.10.0, the pod enters `CrashLoopBackOff` after you add your own certificates in the `certs` section of your values file. The log shows `mkdir: cannot create directory '/srv/nginx/tmp': Read-only file system`.

**Solution**: [Remove the certificates from your Helm release](https://docs.percona.com/percona-monitoring-and-management/3/admin/security/ssl_encryption.md#if-pmm-server-doesnt-start-after-you-add-your-own-certificates).

## Cannot access PMM UI

**Problem**: LoadBalancer external IP is pending or connection is refused.

**Solution**: Verify service configuration:

```sh
# Check service status
kubectl get svc -n monitoring monitoring-service

# Check service endpoints
kubectl get endpoints -n monitoring monitoring-service

# Test connectivity from within the cluster
kubectl run -it --rm debug \
  --image=curlimages/curl \
  --restart=Never \
  -- curl -k https://monitoring-service.monitoring.svc.cluster.local
```

If the LoadBalancer IP stays pending, verify that your cloud provider supports LoadBalancer services, check quota limits, or switch to NodePort or Ingress.

## High memory usage

**Problem**: PMM is consuming excessive memory.

**Solution**: Reduce data retention or increase memory limits.

Check the current memory usage:

```sh
kubectl top pod -n monitoring -l app.kubernetes.io/name=pmm
```

To reduce data retention or increase memory limits, update `values.yaml`:

```yaml
pmmEnv:
  PMM_DATA_RETENTION: "168h"  # 7 days

pmmResources:
  limits:
    memory: "16Gi"
```

Then apply the change:

```sh
helm upgrade pmm percona/pmm \
  --namespace monitoring \
  --values values.yaml
```

## Data not persisting after pod restart

**Problem**: Data is lost after a pod restart.

**Solution**: Verify persistent volume configuration:

```sh
# Check PVC is bound
kubectl get pvc -n monitoring

# Check PV exists
kubectl get pv

# Verify pod is using the PVC
kubectl describe pod -n monitoring -l app.kubernetes.io/name=pmm | grep -A 5 Volumes
```

## Slow pod rescheduling

**Problem**: Pod takes longer than 5 minutes to reschedule after a node failure.

**Solution**: Check node health and volume attachment:

```sh
# Check node status
kubectl get nodes

# Check pod events
kubectl describe pod -n monitoring -l app.kubernetes.io/name=pmm
```

For cloud providers, volume detachment from a failed node can add time before the pod starts on a new node. Using a regional persistent disk (rather than a zonal one) reduces this delay.

## See also

- [Understand PMM on a Kubernetes single instance](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/kubernetes-single-instance.md)
- [Install PMM on a Kubernetes single instance](https://docs.percona.com/percona-monitoring-and-management/3/install-pmm/install-kubernetes-single-instance.md)
