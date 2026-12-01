export interface Problem {
  severity: 'critical' | 'error' | 'warning' | 'notice';
  service?: string;
  node?: string;
  what: string;
  source: 'alert' | 'health' | 'advisor' | 'qan';
  since?: string;
  url?: string;
}

export interface ProblemsResponse {
  problems: Problem[];
  skipped?: string[];
}
