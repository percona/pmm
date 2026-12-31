import type {
  ChatMessagePart,
  ChatToolMessagePart,
} from '@mui/x-chat/headless';
import {
  GRAFANA_SUB_PATH,
  HOME_PATH,
  INVESTIGATIONS_PATH,
} from 'lib/constants';
import {
  describeView,
  isGrafanaPath,
  qanQueryPath,
  toRouterPath,
} from '../../uiState';
import { Messages as BlockMessages } from '../blocks/blocks.messages';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { blockPage } from '../blocks/blocks.utils';
import { SHOW_BLOCK_TOOL } from '../blocks/showBlockTool';
import { GUIDE_TOOL } from '../guides/guideTool';
import { FIND_INVESTIGATIONS_TOOL } from '../investigations/findInvestigationsTool';
import { Messages as PageMessages } from '../pages/pages.messages';
import { pageFromOutput } from '../pages/pageResult';
import { CREATE_PAGE_TOOL, EDIT_PAGE_TOOL } from '../pages/toolNames';
import type { PmmPage } from '../pmmPage';
import { Labels, Messages } from './steps.messages';
import type {
  Step,
  StepLabel,
  StepPeriod,
  StepState,
  ToolStep,
} from './steps.types';

const MAX_NAME = 80;
const MAX_CODE = 2000;
const MAX_REASON = 300;
const HOUR_MS = 3_600_000;

type Invocation = ChatToolMessagePart['toolInvocation'];
// Tool inputs come from the model, and outputs can come from an older chat, so every field is checked.
type Fields = Record<string, unknown>;

const fields = (value: unknown): Fields =>
  typeof value === 'object' && value !== null ? (value as Fields) : {};

const items = (value: unknown) =>
  Array.isArray(value) ? value.map(fields) : [];

const string = (value: unknown) => (typeof value === 'string' ? value : '');

const joined = (values: unknown[], separator: string) =>
  values.map(string).filter(Boolean).join(separator);

// NaN for what is no time, and for one from before PMM has any data.
const parseTime = (value: unknown) => {
  const time = Date.parse(string(value));
  return time > 0 ? time : NaN;
};

const text = (value: unknown, max: number) => {
  const trimmed = string(value).trim();
  return trimmed.length > max
    ? `${trimmed.slice(0, max - 1)}…`
    : trimmed || undefined;
};

// PMM's /mcp tools answer { text, structured }, and the tools of the page their result itself.
const resultOf = (output: unknown): Fields => {
  const outcome = fields(output);
  return 'structured' in outcome ? fields(outcome.structured) : outcome;
};

interface Names {
  // By service ID.
  services: Map<string, string>;
  // Query text by query ID.
  queries: Map<string, string>;
}

// The names that the results give to the IDs that calls use.
const collectNames = (invocations: Invocation[]): Names => {
  const services = new Map<string, string>();
  const queries = new Map<string, string>();
  for (const { output } of invocations) {
    const result = resultOf(output);
    const problems = items(result.problems);
    for (const row of [result, ...items(result.services), ...problems]) {
      const name = string(row.service_name).trim();
      if (typeof row.service_id === 'string' && name) {
        services.set(row.service_id, name);
      }
    }
    for (const row of [result, ...items(result.rows), ...problems]) {
      const id = row.queryid ?? fields(row.query_ref).queryid;
      const query = text(row.fingerprint ?? row.query, MAX_CODE);
      if (typeof id === 'string' && query) {
        queries.set(id, query);
      }
    }
  }
  return { services, queries };
};

interface Call {
  input: Fields;
  result: Fields;
  // Its whole name.
  service?: string;
  queryid?: string;
  // The query text, else its ID.
  query?: string;
}

const readCall = ({ input, output }: Invocation, names: Names): Call => {
  const given = fields(input);
  const result = resultOf(output);
  const refs = [given, given.query_ref, result, result.query_ref].map(fields);
  const find = (name: string) =>
    text(refs.find((ref) => ref[name])?.[name], MAX_CODE);
  const queryid = find('queryid');
  return {
    input: given,
    result,
    service:
      find('service_name') ??
      names.services.get(find('service_id') ?? '') ??
      // A service given as a label filter is only named here.
      (new URLSearchParams(string(result.pmm_url).split('?')[1])
        .get('var-service_name')
        ?.trim() ||
        undefined),
    queryid,
    query: names.queries.get(queryid ?? '') ?? queryid,
  };
};

// The path of a result's link, unless it leads out of the dashboards of this PMM.
const linkedPath = (url: unknown) => {
  const path = typeof url === 'string' ? toRouterPath(url) : null;
  return path && isGrafanaPath(path.split(/[?#]/)[0]) ? path : undefined;
};

const dashboardPage = ({ result }: Call): PmmPage | undefined => {
  const path = linkedPath(result.pmm_url);
  return path ? { label: Messages.openDashboard, path } : undefined;
};

const qanPage = ({ result, queryid, service }: Call): PmmPage | undefined => {
  const path = linkedPath(result.pmm_url);
  if (path) {
    return { label: BlockMessages.openInQan, path };
  }
  const { period_from, period_to } = fields(result.query_ref);
  const [from, to] = [period_from, period_to].map(parseTime);
  if (!queryid || Number.isNaN(from) || Number.isNaN(to)) {
    return undefined;
  }
  return {
    label: BlockMessages.openInQan,
    path: qanQueryPath({
      queryid,
      serviceName: service,
      from: String(from),
      to: String(to),
    }),
  };
};

const metricsPage = ({ input, result }: Call): PmmPage | undefined => {
  const window = fields(result.window);
  // An instant query has no window, only the time of its values.
  const instant = !window.period_from;
  const to = parseTime(
    instant ? items(result.series)[0]?.last_at : window.period_to
  );
  const from = instant ? to - HOUR_MS : parseTime(window.period_from);
  if (
    typeof input.query !== 'string' ||
    Number.isNaN(from) ||
    Number.isNaN(to)
  ) {
    return undefined;
  }
  return {
    label: BlockMessages.openInExplore,
    explore: {
      exprs: [input.query],
      from: new Date(from).toISOString(),
      to: new Date(to).toISOString(),
      instant,
    },
  };
};

const viewOf = (target: unknown) => {
  const [pathname, search = ''] = (toRouterPath(string(target)) ?? '').split(
    '?'
  );
  return describeView(pathname, search, '');
};

const madePage = ({ result }: Call): PmmPage | undefined => {
  const page = pageFromOutput(result);
  return page && { label: PageMessages.open, path: page.path };
};

const blockExprs = ({ queries, query }: Fields) =>
  Array.isArray(queries)
    ? joined(
        items(queries).map(({ expr }) => expr),
        '; '
      )
    : query;

interface ToolDescription {
  label: StepLabel | ((call: Call) => StepLabel);
  code?: (call: Call) => unknown;
  // The page with the same data, for a call that worked.
  page?: (call: Call) => PmmPage | undefined;
}

const TOOLS = new Map<string, ToolDescription>([
  ['pmm_version', { label: Labels.version }],
  ['pmm_inventory', { label: Labels.inventory }],
  ['pmm_catalog', { label: Labels.catalog }],
  [
    'pmm_list_metrics',
    { label: Labels.listMetrics, code: ({ input }) => input.search },
  ],
  [
    'pmm_query_metrics',
    {
      label: Labels.metrics,
      code: ({ input }) => input.query,
      page: metricsPage,
    },
  ],
  [
    'pmm_service_health',
    {
      label: ({ service }) => Labels.health(service),
      page: dashboardPage,
    },
  ],
  [
    'pmm_top_queries',
    {
      label: ({ input, service }) =>
        Labels.topQueries(string(input.order_by), service),
      page: qanPage,
    },
  ],
  [
    'pmm_query_detail',
    {
      label: ({ service }) => Labels.queryDetail(service),
      code: ({ query }) => query,
      page: qanPage,
    },
  ],
  [
    'pmm_get_explain',
    {
      label: ({ service }) => Labels.explain(service),
      code: ({ query }) => query,
      page: qanPage,
    },
  ],
  [
    'pmm_get_schema',
    {
      label: ({ service }) => Labels.schema(service),
      code: ({ input, result, query }) =>
        joined(
          items(result.tables).map(({ name }) => name),
          ', '
        ) || (Array.isArray(input.tables) ? joined(input.tables, ', ') : query),
      page: qanPage,
    },
  ],
  [
    'pmm_get_config',
    {
      label: ({ service }) => Labels.config(service),
      code: ({ input }) => input.filter,
      page: qanPage,
    },
  ],
  [
    'pmm_client_connections',
    {
      label: ({ service }) => Labels.connections(service),
      page: dashboardPage,
    },
  ],
  [
    'pmm_alerts',
    {
      label: Labels.alerts,
      page: () => ({
        label: Messages.openAlertRules,
        path: `${GRAFANA_SUB_PATH}/alerting/list`,
      }),
    },
  ],
  [
    'pmm_problems',
    {
      label: ({ input }) => Labels.problems(text(input.service_name, MAX_NAME)),
      page: () => ({ label: BlockMessages.openProblems, path: HOME_PATH }),
    },
  ],
  [
    FIND_INVESTIGATIONS_TOOL,
    {
      label: ({ service }) => Labels.investigations(service),
      code: ({ input }) => input.search,
      page: () => ({
        label: Messages.openInvestigations,
        path: INVESTIGATIONS_PATH,
      }),
    },
  ],
  [
    GUIDE_TOOL,
    { label: ({ input }) => Labels.guide(text(input.topic, MAX_NAME)) },
  ],
  ['pmm_ui_current_view', { label: Labels.currentView }],
  [
    'pmm_ui_navigate',
    { label: ({ input }) => Labels.navigate(viewOf(input.target).page) },
  ],
  [
    'pmm_ui_open_query',
    { label: Labels.openQuery, code: ({ query }) => query },
  ],
  ['pmm_ui_set_time_range', { label: Labels.timeRange }],
  [
    SHOW_BLOCK_TOOL,
    {
      label: ({ input }) =>
        Labels.block(string(input.type), text(input.title, MAX_NAME)),
      code: ({ input }) => blockExprs(input),
      // A saved block that can't be drawn has no result.
      page: ({ result }) =>
        result.type ? blockPage(result as unknown as BlockSnapshot) : undefined,
    },
  ],
  [
    CREATE_PAGE_TOOL,
    {
      label: ({ input }) => Labels.createPage(text(input.title, MAX_NAME)),
      page: madePage,
    },
  ],
  [EDIT_PAGE_TOOL, { label: Labels.editPage, page: madePage }],
]);

// A tool added to /mcp later: its title, else its name without the prefix.
const unknownTool = (
  toolName: string,
  titles: Map<string, string>
): ToolDescription => {
  const name = toolName.replace(/^pmm_(ui_)?/, '').replace(/_/g, ' ');
  const label =
    text(titles.get(toolName), MAX_NAME) ??
    `${name.charAt(0).toUpperCase()}${name.slice(1)}`;
  return { label: [label, label] };
};

// Drops the first line of PMM's error text, its code, and the class of a JavaScript error.
const failureReason = (message: unknown) =>
  text(string(message).replace(/^(error: \w+\n|\w*Error: )/, ''), MAX_REASON);

// The rest of a hint tells the model what to call next.
const firstSentence = (hint: unknown) =>
  text(string(hint).match(/^.*?\.(?=\s|$)/s)?.[0] ?? hint, MAX_REASON);

const isEmpty = ({ page, total_series, signals }: Fields) =>
  fields(page).total === 0 ||
  total_series === 0 ||
  (items(signals).length > 0 &&
    items(signals).every(({ no_data }) => no_data === true));

const stateOf = (
  { state, output, errorText }: Invocation,
  streaming: boolean
): { state: StepState; reason?: string } => {
  if (state === 'output-error') {
    return { state: 'failed', reason: failureReason(errorText) };
  }
  if (state !== 'output-available') {
    return { state: streaming ? 'running' : 'stopped' };
  }
  const { error, message } = fields(output);
  if (typeof error === 'string') {
    return { state: 'failed', reason: failureReason(message ?? error) };
  }
  const result = resultOf(output);
  return isEmpty(result)
    ? { state: 'empty', reason: firstSentence(result.hint ?? result.note) }
    : { state: 'done' };
};

// Unix milliseconds, which pages take as well, become RFC 3339.
const toTime = (value: unknown) => {
  const time = typeof value === 'number' ? String(value) : string(value);
  return /^\d{12,14}$/.test(time)
    ? new Date(Number(time)).toISOString()
    : text(time, MAX_NAME);
};

const periodOf = ({ input, result }: Call): StepPeriod | undefined => {
  const source = [
    result.window,
    result,
    result.query_ref,
    input.query_ref,
    input,
  ]
    .map(fields)
    .find(({ period_from, from }) => period_from ?? from);
  const from = toTime(source?.period_from ?? source?.from);
  return from
    ? {
        from,
        to: toTime(source?.period_to ?? source?.to) ?? 'now',
        fetchedAt: text(source?.fetchedAt, MAX_NAME),
      }
    : undefined;
};

const toStep = (
  invocation: Invocation,
  names: Names,
  streaming: boolean,
  titles: Map<string, string>
): ToolStep => {
  const { toolCallId, toolName, input, output, errorText } = invocation;
  const { label, code, page } =
    TOOLS.get(toolName) ?? unknownTool(toolName, titles);
  const call = readCall(invocation, names);
  const { state, reason } = stateOf(invocation, streaming);
  return {
    type: 'tool',
    id: toolCallId,
    label:
      typeof label === 'function'
        ? label({ ...call, service: text(call.service, MAX_NAME) })
        : label,
    state,
    reason,
    code: text(code?.(call), MAX_CODE),
    period: periodOf(call),
    page: state === 'done' || state === 'empty' ? page?.(call) : undefined,
    input,
    output: output ?? errorText,
  };
};

interface SourcesOptions {
  // Whether the answer is still being written.
  streaming?: boolean;
  // Titles by tool name, for tools that have no wording here.
  titles?: Map<string, string>;
}

// How an answer was made, read from the parts of its message.
export const sourcesFromParts = (
  parts: ChatMessagePart[],
  { streaming = false, titles = new Map() }: SourcesOptions = {}
): Step[] => {
  const names = collectNames(
    parts.flatMap((part) => (part.type === 'tool' ? [part.toolInvocation] : []))
  );
  return parts.flatMap((part): Step[] => {
    if (part.type === 'tool') {
      return [toStep(part.toolInvocation, names, streaming, titles)];
    }
    if (part.type === 'reasoning' && part.text.trim()) {
      return [
        {
          type: 'reasoning',
          state: streaming && part.state !== 'done' ? 'running' : 'done',
          text: part.text,
        },
      ];
    }
    return [];
  });
};

// The names of the services that an answer read data of.
export const servicesFromParts = (parts: ChatMessagePart[]): string[] => {
  const invocations = parts.flatMap((part) =>
    part.type === 'tool' ? [part.toolInvocation] : []
  );
  const names = collectNames(invocations);
  return invocations.flatMap((invocation) => {
    const { state } = stateOf(invocation, false);
    const { service } = readCall(invocation, names);
    return service && (state === 'done' || state === 'empty') ? [service] : [];
  });
};

export const isToolStep = (step: Step): step is ToolStep =>
  step.type === 'tool';

// What the step did, or was doing when it is not done.
export const stepLabel = ({
  label: [doing, done],
  state,
}: Pick<ToolStep, 'label' | 'state'>) =>
  state === 'done' || state === 'empty' ? done : doing;

export interface StepGroup extends Pick<ToolStep, 'label' | 'state'> {
  id: string;
  count: number;
  failed: number;
}

// Joins calls in a row that say the same, such as a query that the model corrects until it works.
export const groupSteps = (steps: ToolStep[]): StepGroup[] => {
  const groups: StepGroup[] = [];
  for (const { id, label, state } of steps) {
    const failed = state === 'failed' ? 1 : 0;
    const last = groups.at(-1);
    if (last?.label[0] === label[0]) {
      last.count += 1;
      last.failed += failed;
      last.state = state;
    } else {
      groups.push({ id, label, state, count: 1, failed });
    }
  }
  return groups;
};

export const groupText = (group: StepGroup) => {
  const { count, failed, state } = group;
  const label = stepLabel(group);
  return [
    count > 1 ? Messages.repeated(label, count) : label,
    ...(failed > 0 && state !== 'failed' ? [Messages.retried(failed)] : []),
    ...(state === 'failed' || state === 'empty'
      ? [Messages.states[state]]
      : []),
  ].join(' · ');
};
