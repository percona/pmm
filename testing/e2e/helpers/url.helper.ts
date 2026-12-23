import { buildUrl, IQueryParams } from 'build-url-ts';

interface BuildUrlParameters {
  database?: string;
  schema?: string;
  environment?: string;
  nodeName?: string | string[];
  serviceName?: string | string[];
  replicationSet?: string;
  replSetName?: string;
  refresh?: string;
  from?: string;
  to?: string;
  interval?: string;
  cluster?: string | string[];
  set?: string;
  metric?: string;
  viewPanel?: string;
  search?: string;
}

export default class UrlHelper {
  buildUrlWithParameters = (baseUrl: string, parameters: BuildUrlParameters) => {
    const queryParams: IQueryParams = {};

    for (const key of Object.keys(parameters) as (keyof BuildUrlParameters)[]) {
      switch (key) {
        case 'database':
          queryParams['var-database'] = parameters[key];
          break;
        case 'schema':
          queryParams['var-schema'] = parameters[key];
          break;
        case 'environment':
          queryParams['var-environment'] = parameters[key];
          break;
        case 'nodeName':
          queryParams['var-node_name'] = parameters[key];
          break;
        case 'serviceName':
          queryParams['var-service_name'] = parameters[key];
          break;
        case 'replicationSet':
          queryParams['var-replication_set'] = parameters[key];
          break;
        case 'replSetName':
          queryParams['var-rs_nm'] = parameters[key];
          break;
        case 'refresh':
          queryParams['refresh'] = parameters[key];
          break;
        case 'from':
          queryParams.from = parameters[key];
          break;
        case 'to':
          queryParams.to = parameters[key];
          break;
        case 'cluster':
          queryParams['var-cluster'] = parameters[key];
          break;
        case 'set':
          queryParams['var-set'] = parameters[key];
          break;
        case 'interval':
          queryParams['var-interval'] = parameters[key];
          break;
        case 'metric':
          queryParams['var-metric'] = parameters[key];
          break;
        case 'viewPanel':
          queryParams.viewPanel = parameters[key];
          break;
        case 'search':
          queryParams.dimensionSearchText = parameters[key];
          break;
        default:
          throw new Error('Unsupported environment ' + key);
      }
    }

    return buildUrl(baseUrl, { disableCSV: true, queryParams });
  };
}
