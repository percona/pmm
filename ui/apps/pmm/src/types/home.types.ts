export type BlockType =
  | 'text'
  | 'timeseries'
  | 'stat'
  | 'bars'
  | 'top_queries'
  | 'query'
  | 'problems';

export interface ViewQuery {
  expr: string;
  legend?: string;
}

export interface Threshold {
  value?: number;
  expr?: string;
  label: string;
}

export interface Block {
  id: string;
  type: BlockType;
  title?: string;
  width?: 'full' | 'half';
  text?: string;
  queries?: ViewQuery[];
  query?: ViewQuery;
  unit?: string;
  threshold?: Threshold;
  labelName?: string;
  limit?: number;
  serviceName?: string;
  orderBy?: 'load' | 'latency' | 'count';
  queryid?: string;
}

export interface View {
  title: string;
  writtenAt?: string;
  range?: string;
  blocks: Block[];
}

export interface TimeWindow {
  from: Date;
  to: Date;
}

export interface AssistantStep {
  tool: string;
  ok: boolean;
  summary: string;
}

export type StreamEvent =
  | { type: 'step'; step: AssistantStep }
  | { type: 'view'; view: View }
  | { type: 'message'; text: string }
  | { type: 'done'; view: View | null }
  | { type: 'error'; error: string };

export interface AssistantRequest {
  prompt: string;
  range: { expr: string; from: string; to: string };
  view?: View;
  turns?: { prompt: string; message: string }[];
}

export interface Problem {
  severity: string;
  service: string;
  node: string;
  what: string;
  source: string;
  since: string;
  url: string;
}

export interface ProblemsResponse {
  problems: Problem[];
  skipped: string[];
}

export interface Pin {
  id: string;
  spec: View;
  updatedAt: string;
}

export interface PinsResponse {
  views: Pin[];
  version: string;
}

export interface PinViewResponse {
  id: string;
  homeUrl: string;
}

export interface ShareResponse {
  id: string;
  url: string;
}

export interface Share {
  spec: View;
  from: string;
  to: string;
  userLogin: string;
  createdAt: string;
  isOwner: boolean;
}

export interface Series {
  labels: Record<string, string>;
  points: { time: Date; value: number }[];
}

export interface Sample {
  labels: Record<string, string>;
  value: number;
}

export interface TopQuery {
  queryid: string;
  fingerprint: string;
  database: string;
  load: number;
  qps: number;
  numQueries: number;
  avgLatency: number;
}

export interface QueryDetail {
  fingerprint: string;
  avgLatency: number;
  count: number;
  load: number;
  example?: string;
  rowsExamined?: number;
  rowsSent?: number;
  plan?: string;
}
