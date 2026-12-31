import {
  act,
  fireEvent,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { getAlertRule } from 'api/alerting';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { TEST_USER_ADMIN, TEST_USER_VIEWER } from 'utils/testStubs';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import {
  answered,
  answerWith,
  callTool,
  event,
  openPanel,
  questions,
  renderAssistant,
  stubResizeObserver,
  sendInPanel,
} from './testUtils';

vi.mock('api/alerting');
vi.mock('api/metrics');
vi.mock('api/assistant');
vi.mock(import('hooks/api/useAssistant'), async (importOriginal) => ({
  ...(await importOriginal()),
  useAssistantSettings: () =>
    ({ data: { enabled: true, model: 'm' } }) as never,
}));
vi.mock('hooks/api/useMcp', () => ({
  useMcpTools: () => ({
    data: [{ name: 'pmm_new_tool', title: 'A tool of a newer server' }],
  }),
}));
const useProblems = vi.hoisted(() => vi.fn());
vi.mock('hooks/api/useProblems', () => ({ useProblems }));
vi.mock('../WebMcpTools', () => ({ useWebMcpEnabled: () => true }));

const ask = (text: string, user = TEST_USER_ADMIN) => {
  renderAssistant(user);
  openPanel();
  sendInPanel(text);
};

const answerWithBlock = (block: object) =>
  answerWith(callTool('pmm_ui_show_block', block));

const openSteps = async (name: RegExp | string) => {
  fireEvent.click(await screen.findByRole('button', { name }));
  return screen.getByTestId('assistant-sources');
};

const executeTool = vi.fn();

beforeEach(() => {
  window.sessionStorage.clear();
  stubResizeObserver();
  vi.mocked(getMetricsDatasourceUid).mockResolvedValue('uid1');
  vi.mocked(queryRange).mockResolvedValue([]);
  executeTool.mockReset();
  useProblems.mockReset().mockReturnValue({
    data: {
      problems: [1, 2, 3, 4].map((n) => ({
        severity: 'warning',
        source: 'alert',
        what: `Problem ${n}`,
      })),
      total: 4,
      skipped: [],
    },
    dataUpdatedAt: Date.now(),
  });
  Object.defineProperty(document, 'modelContext', {
    value: {
      getTools: async () => [
        { name: 'pmm_query_metrics', inputSchema: '{}' },
        { name: 'pmm_new_tool', inputSchema: '{}' },
      ],
      executeTool,
    },
    configurable: true,
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, 'modelContext');
});

it('draws a block in the answer, and says so in the steps', async () => {
  vi.mocked(queryInstant).mockResolvedValue([{ labels: {}, value: 42 }]);
  answerWithBlock({ type: 'stat', title: 'Uptime', query: 'up' });

  ask('draw');
  await answered();

  expect(screen.getByRole('group', { name: 'Uptime' })).toHaveTextContent('42');
  const steps = await openSteps('How this answer was made · 1 step');
  expect(steps).toHaveTextContent('Showed a number: Uptime');
});

it('draws no card for a block that failed, and says why', async () => {
  vi.mocked(queryInstant).mockResolvedValue([]);
  answerWithBlock({ type: 'stat', title: 'Uptime', query: 'up' });

  ask('draw');
  await answered();

  expect(
    screen.queryByRole('group', { name: 'Uptime' })
  ).not.toBeInTheDocument();
  const steps = await openSteps(/How this answer was made/);
  expect(within(steps).getByTitle('Failed')).toBeInTheDocument();
  expect(steps).toHaveTextContent(/Failed: \S+/);
});

it('names the user and the assistant', async () => {
  answerWith();

  ask('hello');
  await answered();

  expect(screen.getByRole('article', { name: /You/ })).toHaveTextContent(
    'hello'
  );
  expect(
    screen.getByRole('article', { name: /PMM Assistant/ })
  ).toHaveTextContent('Done.');
  expect(
    screen.queryByRole('button', { name: /How this answer was made/ })
  ).not.toBeInTheDocument();
});

it('shows and announces the current step, then puts the steps away', async () => {
  let finish = (_: string) => {};
  executeTool.mockReturnValue(
    new Promise<string>((resolve) => {
      finish = resolve;
    })
  );
  answerWith(callTool('pmm_query_metrics', { query: 'up' }));

  ask('metrics');

  const live = await screen.findByTestId('assistant-live-steps');
  expect(live).toHaveTextContent('Reading metrics');
  expect(within(live).getByLabelText('Running')).toBeInTheDocument();
  expect(live.closest('[aria-live="off"]')).not.toBeNull();
  await waitFor(() =>
    expect(
      screen.getAllByRole('status').map(({ textContent }) => textContent)
    ).toContain('Reading metrics')
  );
  expect(screen.queryByText('pmm_query_metrics')).not.toBeInTheDocument();

  await act(async () => finish('{"text":"","structured":{"total_series":1}}'));
  await answered();

  await screen.findByRole('button', { name: /How this answer was made/ });
  expect(screen.queryByTestId('assistant-live-steps')).not.toBeInTheDocument();
  expect(screen.queryByText('Read metrics')).not.toBeInTheDocument();
});

const metricsResult = JSON.stringify({
  text: 'line 1\nline 2',
  structured: {
    total_series: 1,
    window: {
      period_from: '2026-12-29T10:00:00Z',
      period_to: '2026-12-29T11:00:00Z',
    },
    filler: 'x'.repeat(20_000),
  },
});

it('opens the data of a step in PMM, and its input and output', async () => {
  executeTool.mockResolvedValue(metricsResult);
  answerWith(callTool('pmm_query_metrics', { query: 'rate(q[5m])' }));

  ask('metrics');
  await answered();
  const steps = await openSteps(/1 step/);

  expect(within(steps).getByText('rate(q[5m])')).toBeInTheDocument();
  expect(steps).not.toHaveTextContent('line 1');
  fireEvent.click(
    within(steps).getByRole('button', { name: 'Input and output' })
  );
  expect(
    within(steps).getByRole('region', { name: 'Output' })
  ).toHaveTextContent('line 1');
  expect(steps).toHaveTextContent(
    /Showing the first 10,000 of 20,\d+ characters/
  );

  fireEvent.click(within(steps).getByRole('link', { name: 'Open in Explore' }));
  expect(screen.getByTestId('location-probe')).toHaveTextContent(
    '/graph/explore'
  );
});

it('offers no Explore link to a Viewer', async () => {
  executeTool.mockResolvedValue(metricsResult);
  answerWith(callTool('pmm_query_metrics', { query: 'up' }));

  ask('metrics', TEST_USER_VIEWER);
  await answered();

  expect(
    within(await openSteps(/1 step/)).queryByRole('link')
  ).not.toBeInTheDocument();
});

it('names a tool it has no wording for by its title', async () => {
  executeTool.mockResolvedValue('{"text":"","structured":{}}');
  answerWith(callTool('pmm_new_tool', {}));

  ask('new');
  await answered();

  expect(await openSteps(/1 step/)).toHaveTextContent(
    'A tool of a newer server'
  );
});

it('keeps the reasoning of the model closed, in the steps', async () => {
  answerWith();
  vi.mocked(fetch).mockResolvedValueOnce(
    new Response(
      event({ reasoning_content: 'Let me think.' }, null) +
        event({ content: 'Done.' }, 'stop')
    )
  );

  ask('hello');
  await answered();

  expect(screen.queryByText('Let me think.')).not.toBeInTheDocument();
  await openSteps('How this answer was made');
  fireEvent.click(
    screen.getByRole('button', { name: 'Reasoning of the model' })
  );
  expect(screen.getByText('Let me think.')).toBeInTheDocument();
});

const QUERY_PAGE =
  '/graph/d/pmm-qan/pmm-query-analytics?var-service_name=db1&filter_by=Q1&query_selected=true';
const QUERY_PROMPT =
  'Explain the query Q1 on db1: what it does, why it is slow and how to fix it.';

it('offers three problems, questions about the page and guided checks in a new chat', async () => {
  answerWith();
  renderAssistant();
  openPanel();

  expect(
    screen.getAllByRole('button', { name: /^Investigate: / })
  ).toHaveLength(3);
  expect(screen.getByRole('link', { name: 'Show all 4' })).toHaveAttribute(
    'href',
    '/home'
  );
  expect(
    screen.getByRole('button', { name: 'How are my databases doing?' })
  ).toBeInTheDocument();
  fireEvent.click(screen.getByRole('button', { name: 'Replication lag' }));
  await answered();

  expect(questions()).toEqual([
    expect.stringContaining('Check replication lag.'),
  ]);
  expect(
    screen.queryByRole('button', { name: 'Investigate: Problem 1' })
  ).not.toBeInTheDocument();
});

it('opens and asks about the query on the page', async () => {
  answerWith();
  renderAssistant(TEST_USER_ADMIN, QUERY_PAGE);

  fireEvent.click(screen.getByRole('button', { name: 'Ask about this query' }));
  await answered();

  expect(questions()).toEqual([expect.stringContaining(QUERY_PROMPT)]);
});

it("asks about the alert that fires on its rule's page", async () => {
  answerWith();
  vi.mocked(getAlertRule).mockResolvedValue({
    uid: 'u1',
    name: 'MySQL down',
    alerts: [
      {
        state: 'Alerting',
        labels: { service_name: 'db1' },
        annotations: {},
      },
    ],
  });
  renderAssistant(TEST_USER_ADMIN, '/graph/alerting/grafana/u1/view');
  await waitFor(() =>
    expect(getAlertRule).toHaveBeenCalledExactlyOnceWith(
      'u1',
      expect.any(AbortSignal)
    )
  );
  await act(async () => {});

  fireEvent.click(
    screen.getByRole('button', { name: 'Investigate this alert' })
  );
  await answered();

  expect(questions()).toEqual([
    expect.stringContaining(
      'Investigate the alert "MySQL down" on the service "db1".'
    ),
  ]);
});

it('can open on the page of a query without asking', () => {
  renderAssistant(TEST_USER_ADMIN, QUERY_PAGE);
  openPanel();

  expect(questions()).toEqual([]);
  expect(
    screen.getByRole('button', { name: 'Ask about this query' })
  ).toBeInTheDocument();
  expect(
    screen.getByRole('button', {
      name: 'Would an index help this query?',
    })
  ).toBeInTheDocument();
});

it('asks a question that came during an answer once that answer ends, and keeps the draft', async () => {
  let finish = (_: string) => {};
  executeTool.mockReturnValue(
    new Promise<string>((resolve) => {
      finish = resolve;
    })
  );
  answerWith(
    callTool('pmm_query_metrics', { query: 'up' }),
    event({ content: 'First.' }, 'stop')
  );
  renderAssistant(TEST_USER_ADMIN, QUERY_PAGE);
  openPanel();
  fireEvent.click(screen.getByRole('button', { name: 'Slow queries' }));
  await screen.findByTestId('assistant-live-steps');
  fireEvent.change(screen.getByRole('textbox'), {
    target: { value: 'my draft' },
  });

  fireEvent.click(screen.getByRole('button', { name: 'Ask from the page' }));

  expect(screen.getByText('Next: From the page')).toBeInTheDocument();
  expect(questions()).toHaveLength(1);

  await act(async () => finish('{"text":"","structured":{"total_series":1}}'));
  await answered();

  expect(questions()).toEqual([
    expect.stringContaining('Check for slow queries on db1.'),
    expect.stringContaining('From the page'),
  ]);
  expect(screen.queryByText(/^Next: /)).not.toBeInTheDocument();
  expect(screen.getByRole('textbox')).toHaveValue('my draft');
});

it('says which guide an answer followed', async () => {
  answerWith(callTool('pmm_ui_guide', { topic: 'slow_query' }));

  ask('why is it slow?');
  await answered();

  expect(await openSteps(/1 step/)).toHaveTextContent(
    'Followed the guide: slow queries'
  );
});

it('checks what needs attention only while the empty chat shows', () => {
  renderAssistant();
  const visible = () => useProblems.mock.lastCall?.[0].enabled;

  openPanel();
  expect(visible()).toBe(true);
  fireEvent.click(screen.getByRole('button', { name: 'History' }));
  expect(visible()).toBe(false);
  fireEvent.click(screen.getByRole('button', { name: 'Back to the chat' }));
  expect(visible()).toBe(true);
  fireEvent.click(screen.getByRole('button', { name: 'Close' }));
  expect(visible()).toBe(false);
});

it('says in an empty chat where the questions go', () => {
  renderAssistant();
  openPanel();

  expect(
    screen.getByText(/go to your organization's model provider\.$/)
  ).toBeInTheDocument();
});
