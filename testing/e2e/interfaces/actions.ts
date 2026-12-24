export interface ActionResponse<T> {
  body: T;
  status: number;
  text: string;
}

export interface StartActionBody {
  action_id?: string;
  message?: string;
  pmm_agent_id?: string;
}

export interface ActionResult {
  action_id?: string;
  done?: boolean;
  error?: string;
  output?: string;
}

export type ServiceSummaryAction = 'pt_mongodb_summary' | 'pt_mysql_summary' | 'pt_postgres_summary';
