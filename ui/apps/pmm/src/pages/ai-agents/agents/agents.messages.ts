import { Shared } from '../shared/shared.messages';

export const Messages = {
  intro:
    'Every AI agent PMM sees. Governed agents use at least one door PMM controls: your LLM gateway or database access through PMM. Observed agents only send telemetry.',
  add: 'Add agent',
  filters: {
    kind: 'Kind',
    all: 'All',
    status: 'Status',
    anyStatus: 'Any status',
    search: 'Search agents',
  },
  counts: (total: number, governed: number, observed: number) =>
    `${total} agent${total === 1 ? '' : 's'} · ${governed} governed · ${observed} observed`,
  columns: {
    name: 'Agent',
    kind: 'Kind',
    doors: 'Doors',
    owner: 'Owner',
    framework: 'Framework',
    runs: 'Runs',
    errorRate: 'Failed',
    cost: 'Cost',
    status: 'Status',
  },
  noOwner: 'No owner',
  noFramework: 'Unknown',
  costSource: {
    gateway: 'via gateway',
    reported: 'reported',
    agent: 'reported',
    both: 'mixed',
    mixed: 'mixed',
  } as Record<string, string>,
  costSourceHelp: {
    gateway: 'Spend your LLM gateway counted for its key.',
    reported: 'Cost the agent reports in its own telemetry.',
    agent: 'Cost the agent reports in its own telemetry.',
    both: 'Part counted by your LLM gateway, part reported by the agent itself.',
    mixed:
      'Part counted by your LLM gateway, part reported by the agent itself.',
  } as Record<string, string>,
  lastSeen: (ago: string) => `seen ${ago}`,
  neverSeen: 'not seen yet',
  sevenDays: 'Last 7 days',
  claim: 'Claim',
  remove: 'Remove',
  claimFor: (name: string) => `Claim ${name}`,
  empty: {
    title: 'No AI agents yet',
    description:
      'Agents show up here once they send OpenTelemetry to PMM. Add an agent to give it a gateway key, a database role and a telemetry token.',
  },
  noMatch: 'No agent matches these filters',
  clearFilters: 'Clear filters',
  identities: (n: number) =>
    n === 1
      ? 'An agent platform vouched for 1 agent identity that waits for review.'
      : `Agent platforms vouched for ${n} agent identities that wait for review.`,
  reviewIdentities: 'Review',
  claimDialog: {
    help: 'Record who owns this agent. It changes nothing about what PMM can control.',
    owner: 'Owner',
    ownerHelp: 'A person or a mailbox, for example team-data@example.com',
    team: 'Team',
    description: 'What it does',
    save: 'Save',
    cancel: 'Cancel',
    done: (name: string) => `${name} is claimed`,
  },
  kind: Shared.kind,
  status: Shared.status,
};
