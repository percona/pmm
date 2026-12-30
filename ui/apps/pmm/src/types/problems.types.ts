export type ProblemSeverity = 'critical' | 'error' | 'warning' | 'notice';
export type ProblemSource = 'alert' | 'health' | 'advisor' | 'query';

export interface Problem {
  severity: ProblemSeverity;
  source: ProblemSource;
  what: string;
  serviceName?: string;
  nodeName?: string;
  // RFC 3339.
  since?: string;
  queryid?: string;
  // On PMM's public address, which can differ from this tab's.
  pmmUrl?: string;
}

// A source that PMM did not read, or not in full, for this user.
export interface SkippedSource {
  source: ProblemSource;
  reason: string;
}

export interface Problems {
  problems: Problem[];
  // All matching problems, which can be more than those listed.
  total: number;
  skipped: SkippedSource[];
}
