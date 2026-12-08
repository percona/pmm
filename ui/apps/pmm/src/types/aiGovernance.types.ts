export const PROMPT_VERSIONS = ['v1', 'v2'] as const;

export type PromptVersion = (typeof PROMPT_VERSIONS)[number];

export interface GovernedAgent {
  name: string;
  blocked: boolean;
  maxBudget: number;
  /** USD spent through the LLM gateway; null when the gateway did not answer. */
  spend: number | null;
  promptVersion: string;
  permissions: string[];
  pendingApprovals: number;
  hasLlmKey: boolean;
}

export type ApprovalStatus =
  | 'pending'
  | 'approved'
  | 'rejected'
  | 'executed'
  | 'failed';

export interface Approval {
  id: number;
  agent: string;
  tool: string;
  args: Record<string, unknown>;
  status: ApprovalStatus;
  /** Unix time in seconds. */
  createdAt: number;
  decidedAt: number | null;
  result: string | null;
}

export type ApprovalDecision = 'approve' | 'reject';

export interface AuditRow {
  /** Unix time in seconds. */
  ts: number;
  actor: string;
  agent: string;
  action: string;
  tool: string;
  result: string;
  detail: string;
}

export interface SqlScore {
  ts: number;
  agent: string;
  tool: string;
  promptVersion: string;
  queryid: string;
  /** 0 to 100. */
  score: number;
  reasons: string[];
  meanMs: number;
  calls: number;
  query: string;
}

export interface RecallSample {
  recallAt10: number;
  efSearch: number | null;
  indexPresent: boolean;
  questions: number;
  ts: number;
}

export interface EvalState {
  sql: SqlScore[];
  /** Null until the first recall sample. */
  recall: RecallSample | null;
  sqlEvalStatus: string;
  recallEvalStatus: string;
}

export interface RcaResult {
  markdown: string;
}

export interface AgentChangeResult {
  /** "ok", or the LLM gateway's error when it did not apply the change. */
  gateway: string;
}
