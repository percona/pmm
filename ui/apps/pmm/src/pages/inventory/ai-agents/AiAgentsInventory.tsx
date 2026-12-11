import { AgentsList } from 'pages/ai-agents/agents/AgentsList';
import { AiThemeScope } from 'pages/ai-agents/shared/AiPage';
import type { FC } from 'react';

/** AI agents next to services and nodes: the one list of every agent PMM governs or only sees. */
export const AiAgentsInventory: FC = () => (
  <AiThemeScope>
    <AgentsList />
  </AiThemeScope>
);
