import DashboardInterface from '@interfaces/dashboard';
import { GrafanaPanel } from '@interfaces/grafanaPanel';
import BasePage from '@pages/base.page';

export default class KubernetesOverviewDashboard extends BasePage implements DashboardInterface {
  url = 'graph/d/k8s-overview/kubernetes-overview';
  metrics: GrafanaPanel[] = [];
  noDataMetrics: string[] = [];
  builders = {};
  buttons = {};
  elements = {
    // The cluster summary is an untitled canvas, so only its grid position names it.
    clusterSummary: this.grafanaIframe().locator('[data-griditem-key="grid-item-1"]'),
  };
  inputs = {};
  messages = {};

  clusterSummaryText = (clusters: number, nodes: number): RegExp =>
    new RegExp(`^K8s clusters\\s+${clusters}\\s+Nodes ready\\s+${nodes}\\s*/${nodes}\\s`);
}
