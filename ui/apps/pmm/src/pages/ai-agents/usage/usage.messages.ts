import { formatCount } from '../shared/format';

export const Messages = {
  title: 'Coding agents',
  intro:
    'How people use coding agents such as Claude Code: cost, time and output per person, team and repository. It comes from the telemetry the agents send to PMM.',
  range: 'Time range',
  days: (d: number) => `${d} days`,
  loading: 'Loading…',
  empty: {
    title: 'No coding agent usage yet',
    description:
      'Coding agents show up here once they send OpenTelemetry metrics to PMM. For Claude Code, set CLAUDE_CODE_ENABLE_TELEMETRY=1 and point its OTLP exporter at PMM.',
  },
  kpis: {
    cost: 'Cost',
    people: 'People',
    teams: (n: number) => `${n} team${n === 1 ? '' : 's'}`,
    sessions: 'Sessions',
    active: 'Active time',
    lines: 'Lines added',
    commits: 'Commits',
  },
  chart: {
    title: 'Cost and sessions per day',
    subtitle: 'Cost as the agents report it',
    cost: 'Cost',
    sessions: 'Sessions',
    empty: 'No usage in this time range.',
  },
  people: {
    title: 'People',
    person: 'Person',
    team: 'Team',
    sessions: 'Sessions',
    active: 'Active',
    tokens: 'Tokens',
    lines: 'Lines added',
    commits: 'Commits',
    cost: 'Cost',
    empty: 'No one used a coding agent in this time range',
  },
  teams: {
    title: 'Teams',
    team: 'Team',
    people: 'People',
    cost: 'Cost',
    none: 'No team',
    empty: 'No team reported.',
  },
  repos: {
    title: 'Repositories',
    repo: 'Repository',
    people: 'People',
    cost: 'Cost',
    empty: 'No repository reported.',
  },
  models: 'Models by cost',
  tools: 'Top tools',
  skills: 'Top skills',
  mcp: 'Top MCP servers',
  noneSeen: 'None seen',
  calls: (n: number) => `${formatCount(n)} calls`,
};
