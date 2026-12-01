export interface AssistantStep {
  tool: string;
  ok: boolean;
  summary: string;
}

export interface AssistantPanelResult {
  panel_id: number;
  dashboard_url: string;
  preview?: unknown[];
}

export interface AssistantResponse {
  message: string;
  panel?: AssistantPanelResult;
  steps?: AssistantStep[];
}
