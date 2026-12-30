export type TopQueriesOrder = 'load' | 'latency' | 'count';

export interface TopQuery {
  queryid: string;
  fingerprint: string;
  // Total query time divided by the period's length.
  load: number;
  count: number;
  // Seconds.
  latency: number;
}

export interface QueryDetail extends Omit<TopQuery, 'queryid'> {
  // Averages per call; QAN has them for some engines only.
  rowsExamined?: number;
  rowsSent?: number;
}
