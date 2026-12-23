export enum DatasourceType {
  node = 'node',
  mysql = 'mysql',
  postgresql = 'postgresql',
  mongodb = 'mongodb',
}

export interface PTSummaryQueryType {
  type?: DatasourceType;
  variableName?: string;
}

export interface ActionResult {
  value: string | null;
  error: string;
}

export type ServiceActionKey =
  | 'pt_mysql_summary'
  | 'pt_postgres_summary'
  | 'pt_mongodb_summary';

export interface ActionStarted {
  action_id: string;
  pmm_agent_id: string;
}

export interface StartNodeActionRequest {
  node_id: string;
}

export type StartServiceActionRequest = Partial<
  Record<ServiceActionKey, { service_id: string }>
>;

export type StartServiceActionResponse = Partial<
  Record<ServiceActionKey, ActionStarted>
>;

export interface ActionResponse {
  action_id?: string;
  pmm_agent_id?: string;
  output?: string;
  done?: boolean;
  error?: string;
}
