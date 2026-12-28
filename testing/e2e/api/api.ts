import InventoryApi from './inventory.api';
import { APIRequestContext } from '@playwright/test';
import BackupsApi from '@api/backups.api';
import GrafanaApi from '@api/grafana.api';
import RealTimeAnalyticsApi from '@api/realtimeanalytics.api';
import SettingsApi from '@api/settings.api';
import AccessControlApi from '@api/accessControl.api';
import ActionsApi from '@api/actions.api';
import DatasourceProxyApi from '@api/datasourceProxy.api';
import ServerApi from '@api/server.api';
import AlertingApi from '@api/alerting.api';
import AnnotationApi from '@api/annotation.api';
import RemoteInstanceApi from '@api/remoteInstance.api';
import HaApi from '@api/ha.api';
import ManagementApi from '@api/management.api';
import PrometheusApi from '@api/prometheus.api';
import DumpApi from '@api/dump.api';
import QanApi from '@api/qan.api';
import AdvisorsApi from '@api/advisors.api';
import MailpitApi from '@api/mailpit.api';

export default class Api {
  readonly accessControlApi: AccessControlApi;
  readonly actionsApi: ActionsApi;
  readonly advisorsApi: AdvisorsApi;
  readonly alertingApi: AlertingApi;
  readonly annotationApi: AnnotationApi;
  readonly backupsApi: BackupsApi;
  readonly datasourceProxyApi: DatasourceProxyApi;
  readonly dumpApi: DumpApi;
  readonly grafanaApi: GrafanaApi;
  readonly haApi: HaApi;
  readonly inventoryApi: InventoryApi;
  readonly mailpitApi: MailpitApi;
  readonly managementApi: ManagementApi;
  readonly prometheusApi: PrometheusApi;
  readonly qanApi: QanApi;
  readonly realTimeAnalyticsApi: RealTimeAnalyticsApi;
  readonly remoteInstanceApi: RemoteInstanceApi;
  readonly serverApi: ServerApi;
  readonly settingsApi: SettingsApi;

  constructor(request: APIRequestContext) {
    this.accessControlApi = new AccessControlApi(request);
    this.actionsApi = new ActionsApi(request);
    this.advisorsApi = new AdvisorsApi(request);
    this.alertingApi = new AlertingApi(request);
    this.annotationApi = new AnnotationApi(request);
    this.backupsApi = new BackupsApi(request);
    this.datasourceProxyApi = new DatasourceProxyApi(request);
    this.dumpApi = new DumpApi(request);
    this.haApi = new HaApi(request);
    this.inventoryApi = new InventoryApi(request);
    this.mailpitApi = new MailpitApi(request);
    this.managementApi = new ManagementApi(request);
    this.prometheusApi = new PrometheusApi(request);
    this.qanApi = new QanApi(request);
    this.grafanaApi = new GrafanaApi(request);
    this.realTimeAnalyticsApi = new RealTimeAnalyticsApi(request);
    this.remoteInstanceApi = new RemoteInstanceApi(request);
    this.serverApi = new ServerApi(request);
    this.settingsApi = new SettingsApi(request);
  }
}
