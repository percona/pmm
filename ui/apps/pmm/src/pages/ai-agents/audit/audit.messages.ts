import { Shared } from '../shared/shared.messages';

export const Messages = {
  title: 'Audit',
  intro:
    'Every change to agents and every decision PMM made for them: who did it, when, and what happened.',
  ranges: Shared.ranges,
  filters: {
    agent: 'Agent',
    allAgents: 'All agents',
    action: 'Action',
    allActions: 'All actions',
    actor: 'Done by',
    anyone: 'Anyone',
    search: 'Search details',
  },
  allAgents: 'All agents',
  export: { csv: 'Export CSV', json: 'Export JSON' },
  exportHelp: (range: string) =>
    `Exports cover the ${range.toLowerCase()} and ignore the other filters.`,
  columns: {
    ts: 'Time',
    actor: 'Done by',
    agent: 'Agent',
    action: 'Action',
    tool: 'Tool',
    result: 'Result',
    detail: 'Detail',
  },
  empty: 'No audit records yet',
  emptyHint:
    'Records appear when someone changes an agent or an agent asks PMM for access.',
  noMatch: 'No record matches these filters',
};
