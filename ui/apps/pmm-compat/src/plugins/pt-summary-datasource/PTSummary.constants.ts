import { DatasourceType, type ServiceActionKey } from './PTSummary.types';

export const ACTIONS_URL = '/v1/actions';

export const ACTION_POLL_INITIAL_DELAY_MS = 500;

export const ACTION_POLL_ATTEMPTS = 10;

export const DEFAULT_VARIABLE_NAMES: Record<DatasourceType, string> = {
  [DatasourceType.node]: 'node_id',
  [DatasourceType.mysql]: 'service_name',
  [DatasourceType.postgresql]: 'service_name',
  [DatasourceType.mongodb]: 'service-name',
};

export const SERVICE_ACTION_KEYS: Partial<
  Record<DatasourceType, ServiceActionKey>
> = {
  [DatasourceType.mysql]: 'pt_mysql_summary',
  [DatasourceType.postgresql]: 'pt_postgres_summary',
  [DatasourceType.mongodb]: 'pt_mongodb_summary',
};
