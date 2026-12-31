import { Messages as GuideMessages } from '../guides/guides.messages';
import type { StepLabel, StepState } from './steps.types';

const of = (service?: string) => (service ? ` of ${service}` : '');
const on = (service?: string) => (service ? ` on ${service}` : '');
const both = (doing: string, done: string, rest = ''): StepLabel => [
  doing + rest,
  done + rest,
];

const RANKINGS = new Map([
  ['avg_query_time', 'slowest'],
  ['count', 'most frequent'],
]);
const PAGES = {
  qan: 'Query Analytics',
  dashboard: 'a dashboard',
  alert: 'an alert rule',
  assistant_page: 'a page of the assistant',
  pmm: 'a page of PMM',
};
// The other blocks are charts.
const BLOCKS = new Map([
  ['stat', 'a number'],
  ['top_queries', 'a list of queries'],
  ['query', 'a query'],
  ['problems', 'what needs attention'],
]);

export const Labels = {
  version: both('Checking', 'Checked', ' the PMM version'),
  inventory: both('Listing', 'Listed', ' the services'),
  catalog: both('Looking up', 'Looked up', ' the metrics catalog'),
  listMetrics: both('Looking up', 'Looked up', ' metric names'),
  metrics: both('Reading', 'Read', ' metrics'),
  health: (service?: string) =>
    both('Checking', 'Checked', ` the health of ${service ?? 'a service'}`),
  topQueries: (orderBy: string, service?: string) =>
    both(
      'Looking up',
      'Looked up',
      ` the ${RANKINGS.get(orderBy) ?? 'top'} queries${of(service)}`
    ),
  queryDetail: (service?: string) =>
    both('Reading', 'Read', ` the details of a query${on(service)}`),
  explain: (service?: string) =>
    both('Getting', 'Got', ` the execution plan of a query${on(service)}`),
  schema: (service?: string) =>
    both('Reading', 'Read', ` table definitions${of(service)}`),
  config: (service?: string) =>
    both('Reading', 'Read', ` the configuration${of(service)}`),
  connections: (service?: string) =>
    both('Reading', 'Read', ` the client connections${of(service)}`),
  alerts: both('Checking', 'Checked', ' the alerts'),
  problems: (service?: string) =>
    both('Checking', 'Checked', ` what needs attention${on(service)}`),
  investigations: (service?: string) =>
    both('Searching', 'Searched', ` the saved investigations${of(service)}`),
  guide: (topic = '') => {
    const name = new Map(Object.entries(GuideMessages.topics)).get(topic);
    return both(
      'Following',
      'Followed',
      topic ? ` the guide: ${(name ?? topic).toLowerCase()}` : ' a guide'
    );
  },
  currentView: both('Looking', 'Looked', ' at the page you have open'),
  navigate: (page: keyof typeof PAGES) =>
    both('Opening', 'Opened', ` ${PAGES[page]}`),
  openQuery: both('Opening', 'Opened', ' a query in Query Analytics'),
  timeRange: both('Changing', 'Changed', ' the time range'),
  block: (type: string, title?: string) => {
    const rest = title ? `: ${title}` : '';
    return BLOCKS.has(type)
      ? both('Showing', 'Showed', ` ${BLOCKS.get(type)}${rest}`)
      : both('Drawing', 'Drew', ` a chart${rest}`);
  },
  createPage: (title?: string) =>
    both('Making', 'Made', ` a page${title ? `: ${title}` : ''}`),
  editPage: both('Changing', 'Changed', ' the open page'),
};

export const Messages = {
  title: 'How this answer was made',
  steps: (count: number) => (count === 1 ? '1 step' : `${count} steps`),
  earlier: (count: number) =>
    count === 1 ? '1 earlier step' : `${count} earlier steps`,
  repeated: (label: string, count: number) => `${label} ×${count}`,
  retried: (count: number) => `${count} retried`,
  states: {
    running: 'Running',
    done: 'Done',
    empty: 'Nothing found',
    failed: 'Failed',
    stopped: 'Stopped',
  } satisfies Record<StepState, string>,
  withReason: (state: string, reason: string) => `${state}: ${reason}`,
  thinking: 'Thinking',
  reasoning: 'Reasoning of the model',
  raw: 'Input and output',
  input: 'Input',
  output: 'Output',
  cut: (shown: number, total: number) =>
    `Showing the first ${shown.toLocaleString('en')} of ${total.toLocaleString('en')} characters.`,
  openDashboard: 'Open the dashboard',
  openAlertRules: 'Open the alert rules',
  openInvestigations: 'Open the investigations',
};
