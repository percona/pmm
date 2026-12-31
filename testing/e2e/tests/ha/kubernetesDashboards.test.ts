import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';

pmmTest.beforeEach(async ({ api, grafanaHelper, haClusterHelper }) => {
  await grafanaHelper.authorize();
  await haClusterHelper.ensureServing(api.haApi);
});

pmmTest(
  'PMM-T00030 - Verify PMM HA reports its own cluster to the Kubernetes dashboards and menu @pmm-ha',
  async ({ api, dashboard, haClusterHelper, k8sHelper, leftNavigation, page }) => {
    const clusterId = haClusterHelper.releaseName();
    const nodeCount = k8sHelper.getNodeNames().length;

    expect(clusterId, 'The PMM Server StatefulSet must carry its Helm release name').not.toEqual('');
    expect(nodeCount, 'kubectl must list at least one node').toBeGreaterThan(0);

    await pmmTest.step(`Verify every node reports under k8s_cluster_id "${clusterId}"`, async () => {
      await expect(async () => {
        expect(
          await api.prometheusApi.instantQueryValue(`count(kube_node_info{k8s_cluster_id="${clusterId}"})`),
          'kube_node_info series of the PMM HA cluster',
        ).toEqual(nodeCount);
      }).toPass({ intervals: [Timeouts.FIVE_SECONDS], timeout: Timeouts.TWO_MINUTES });
    });

    await pmmTest.step('Verify every Kubernetes scrape job carries the cluster id', async () => {
      const samples = await api.prometheusApi.instantQuery(
        'count by (job, k8s_cluster_id) (up{job=~"kubelet|cadvisor|kube-state-metrics|node-exporter|openshift-node-exporter"})',
      );

      expect(
        samples
          .map(({ metric }) => `${metric.job.replace(/^openshift-/, '')}: ${metric.k8s_cluster_id}`)
          .sort(),
        'k8s_cluster_id of each Kubernetes scrape job',
      ).toEqual(
        ['cadvisor', 'kube-state-metrics', 'kubelet', 'node-exporter'].map((job) => `${job}: ${clusterId}`),
      );
    });

    await pmmTest.step(`Verify kube-state-metrics reports "${clusterId}-pg-db" as ready`, async () => {
      const samples = await api.prometheusApi.instantQuery(
        `kube_pg_status_state{name="${clusterId}-pg-db",state="ready"}`,
      );

      expect(
        samples.map(({ metric, value }) => `${metric.k8s_cluster_id}: ${value[1]}`),
        'Ready state of the PerconaPGCluster per k8s_cluster_id',
      ).toEqual([`${clusterId}: 1`]);
    });

    const folderUid = await pmmTest.step(
      'Verify the "Kubernetes" folder holds the Kubernetes dashboards',
      async () => {
        const uid = await api.grafanaApi.getFolderUid('Kubernetes');
        const dashboards = await api.grafanaApi.searchDashboards(uid);

        expect(
          dashboards
            .map(({ tags, uid: dashboardUid }) => `${dashboardUid}: ${[...tags].sort().join(', ')}`)
            .sort(),
          'Dashboards of the "Kubernetes" folder and their tags',
        ).toEqual(
          [
            'k8s-cluster-summary',
            'k8s-clusters',
            'k8s-db-cluster',
            'k8s-db-clusters',
            'k8s-node',
            'k8s-overview',
            'k8s-pod',
          ].map((dashboardUid) => `${dashboardUid}: Kubernetes, Percona`),
        );

        return uid;
      },
    );

    await pmmTest.step('Verify the "Kubernetes" menu on a fresh page load', async () => {
      await page.goto(dashboard.home.url);
      await expect(leftNavigation.builders.kubernetesNavItem()).toHaveAttribute(
        'href',
        leftNavigation.kubernetesMenuHrefs.overview,
        { timeout: Timeouts.ONE_MINUTE },
      );

      for (const [child, href] of Object.entries(leftNavigation.kubernetesMenuHrefs)) {
        await expect(leftNavigation.builders.kubernetesNavItem(child)).toHaveAttribute('href', href);
      }

      await expect(leftNavigation.builders.kubernetesNavItem('other-dashboards')).toHaveAttribute(
        'href',
        leftNavigation.kubernetesOtherDashboardsHref(folderUid),
      );
    });

    await pmmTest.step(
      `Verify the Kubernetes Overview shows 1 cluster and ${nodeCount} ready nodes`,
      async () => {
        await leftNavigation.elements.timePickerOpenButton.waitFor({ timeout: Timeouts.ONE_MINUTE });
        await leftNavigation.builders.kubernetesNavItem().click();
        await expect(page).toHaveURL(new RegExp(dashboard.kubernetesOverview.url), {
          timeout: Timeouts.THIRTY_SECONDS,
        });
        await expect(dashboard.kubernetesOverview.elements.clusterSummary).toHaveText(
          dashboard.kubernetesOverview.clusterSummaryText(1, nodeCount),
          { timeout: Timeouts.ONE_MINUTE, useInnerText: true },
        );
      },
    );
  },
);
