import type { PmmPage } from '../pmmPage';

// Stopped: the answer ended before the tool did.
export type StepState = 'running' | 'done' | 'empty' | 'failed' | 'stopped';

// "Reading metrics" while it runs or when it failed, and "Read metrics" once it is done.
export type StepLabel = [doing: string, done: string];

export interface StepPeriod {
  // RFC 3339, or as the model gave it, such as now-6h.
  from: string;
  to: string;
  fetchedAt?: string;
}

export interface ToolStep {
  type: 'tool';
  id: string;
  label: StepLabel;
  state: StepState;
  // Why it failed, or what to know about an empty result.
  reason?: string;
  // The query text or MetricsQL expression that it is about.
  code?: string;
  period?: StepPeriod;
  // When its answer was written, in RFC 3339, for a step that shows outside of its chat.
  at?: string;
  page?: PmmPage;
  input: unknown;
  output: unknown;
}

export interface ReasoningStep {
  type: 'reasoning';
  state: 'running' | 'done';
  text: string;
}

export type Step = ToolStep | ReasoningStep;
