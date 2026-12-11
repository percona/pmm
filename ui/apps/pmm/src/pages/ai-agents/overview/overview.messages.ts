import { formatCount } from '../shared/format';
import { Shared } from '../shared/shared.messages';

export const Messages = {
  title: 'AI overview',
  intro:
    'What your AI agents did, what they cost and what needs a person. Control happens at two doors: your LLM gateway and database access through PMM.',
  loading: 'Loading…',
  ranges: Shared.ranges,
  empty: {
    title: 'No AI agents yet',
    description:
      'Agents show up here once they send OpenTelemetry to PMM. Add an agent to give it a gateway key, a database role and a telemetry token.',
    add: 'Add agent',
  },
  kpis: {
    agents: 'Agents',
    agentsSub: (governed: number, observed: number) =>
      `${governed} governed · ${observed} observed`,
    runs: 'Runs',
    dataActions: (reads: number, writes: number) =>
      `${formatCount(reads)} data reads · ${formatCount(writes)} writes`,
    errors: 'Failed runs',
    errorRate: (rate: string) => `${rate} of runs`,
    cost: 'Model cost',
    costSplit: (gateway: string, reported: string) =>
      `via your gateway ${gateway} · reported by agents ${reported}`,
    alerts: 'Firing alerts',
    alertsSub: 'Open the alert list',
    approvals: 'To approve',
    approvalsSub: 'Writes waiting for a person',
  },
  chart: {
    title: 'Cost and runs',
    subtitle: (range: string) => `${range}, in hourly or daily steps`,
    cost: 'Cost',
    runs: 'Runs',
    errors: 'Failed',
    empty: 'No runs in this time range.',
  },
  top: {
    title: 'Busiest agents',
    all: 'All agents',
    agent: 'Agent',
    kind: 'Kind',
    runs: 'Runs',
    errorRate: 'Failed',
    cost: 'Cost',
    empty: 'No agent ran in this time range.',
  },
  alerts: {
    title: 'Firing alerts',
    all: 'All alerts',
    since: (ago: string) => `since ${ago}`,
    empty: 'No alert is firing.',
  },
  approvals: {
    title: 'Waiting for approval',
    review: 'Review',
    all: 'All approvals',
    actingFor: (user: string) => `for ${user}`,
    empty: 'Nothing is waiting for approval.',
  },
};
