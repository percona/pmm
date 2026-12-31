import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { getAlertmanagerAlerts, getPrometheusAlertRules } from 'api/alerting';
import { searchInvestigations } from 'api/assistant';
import type {
  AlertmanagerAlert,
  PrometheusAlertItem,
  PrometheusAlertRuleItem,
  PrometheusAlertRulesResponse,
} from 'types/alerting.types';
import type { Investigation } from 'types/assistant.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  AssistantProvider,
  useAssistant,
} from 'webmcp/assistant/assistantContext';
import { INVESTIGATION } from 'webmcp/assistant/investigations/testInvestigation';
import { FiringAlerts } from './FiringAlerts';

vi.mock('api/alerting');
vi.mock('api/assistant');

const getRules = vi.mocked(getPrometheusAlertRules);
const getSilenced = vi.mocked(getAlertmanagerAlerts);
const search = vi.mocked(searchInvestigations);

const alertOf = (
  service: string,
  fields: Partial<PrometheusAlertItem> = {}
): PrometheusAlertItem => ({
  state: 'Alerting',
  activeAt: '2026-12-30T14:00:00Z',
  labels: { severity: 'warning', service_name: service },
  annotations: { summary: `${service} is slow` },
  ...fields,
});

const rulesOf = (
  ...rules: PrometheusAlertRuleItem[]
): PrometheusAlertRulesResponse => ({ data: { groups: [{ rules }] } });

const ruleWith = (
  ...alerts: PrometheusAlertItem[]
): PrometheusAlertRuleItem => ({ uid: 'u1', name: 'Slow', alerts });

const services = (count: number) =>
  Array.from({ length: count }, (_, i) => alertOf(`db${i + 1}`));

const found = (...changes: Partial<Investigation>[]) => ({
  investigations: changes.map((fields) => ({ ...INVESTIGATION, ...fields })),
  totalItems: changes.length,
});

const Asked = () => (
  <output data-testid="asked">
    {JSON.stringify(useAssistant().question ?? null)}
  </output>
);
const asked = () =>
  JSON.parse(screen.getByTestId('asked').textContent ?? 'null');

const renderSection = () =>
  render(
    <TestWrapper
      userContext={{
        isLoading: false,
        user: {
          ...TEST_USER_ADMIN,
          preferences: { ...TEST_USER_ADMIN.preferences, timezone: 'UTC' },
        },
      }}
    >
      {wrapWithQueryProvider(
        <AssistantProvider>
          <FiringAlerts max={5} />
          <Asked />
        </AssistantProvider>
      )}
    </TestWrapper>
  );

const rows = () => screen.findAllByRole('listitem');
const checkbox = (name: RegExp) => screen.findByRole('checkbox', { name });
const investigate = () => screen.getByRole('button', { name: /^Investigate/ });

beforeEach(() => {
  window.sessionStorage.clear();
  getRules.mockReset().mockResolvedValue(rulesOf(ruleWith(alertOf('db1'))));
  getSilenced.mockReset().mockResolvedValue([]);
  search.mockReset().mockResolvedValue(found());
});

afterEach(() => vi.useRealTimers());

describe('FiringAlerts', () => {
  it('lists what fires, the most severe first and then the newest', async () => {
    const at = (service: string, severity: string, activeAt: string) =>
      alertOf(service, {
        labels: { severity, service_name: service },
        activeAt,
      });
    const silenced = alertOf('silenced');
    getRules.mockResolvedValue(
      rulesOf(
        ruleWith(
          at('old', 'warning', '2026-12-30T10:00:00Z'),
          at('odd', 'custom', '2026-12-30T13:00:00Z'),
          at('new', 'warning', '2026-12-30T12:00:00Z'),
          at('worst', 'critical', '2026-12-30T09:00:00Z'),
          alertOf('ending', {
            state: 'Recovering',
            activeAt: '2026-12-30T11:00:00Z',
          }),
          alertOf('pending', { state: 'Pending' }),
          alertOf('normal', { state: 'Normal' }),
          silenced
        )
      )
    );
    getSilenced.mockResolvedValue([
      {
        labels: silenced.labels,
        status: { state: 'suppressed', silencedBy: ['s1'], inhibitedBy: [] },
      } as unknown as AlertmanagerAlert,
    ]);
    renderSection();

    const items = await rows();
    expect(
      items.map((item) => within(item).getByText(/ is slow$/).textContent)
    ).toEqual([
      'worst is slow',
      'new is slow',
      'ending is slow',
      'old is slow',
      'odd is slow',
    ]);
    expect(items[0]).toHaveTextContent('Critical');
    expect(items[0]).toHaveTextContent(/Slow · worst · since .*09:00/);
    expect(
      within(items[0]).getByRole('link', { name: 'Open the alert rule: Slow' })
    ).toHaveAttribute('href', '/graph/alerting/grafana/u1/view');
  });

  it('asks one question about the selected alerts', async () => {
    getRules.mockResolvedValue(
      rulesOf(ruleWith(alertOf('db1'), alertOf('db2')), {
        ...ruleWith(alertOf('db3', { activeAt: '2026-12-30T13:00:00Z' })),
        uid: 'u2',
        name: 'Down',
      })
    );
    renderSection();

    fireEvent.click(await checkbox(/db1 is slow/));
    expect(investigate()).toHaveTextContent(/^Investigate$/);
    fireEvent.click(await checkbox(/db2 is slow/));
    fireEvent.click(await checkbox(/db3 is slow/));
    fireEvent.click(
      screen.getByRole('button', { name: 'Investigate 3 alerts' })
    );

    expect(asked()).toEqual({
      newChat: true,
      alertRuleUids: ['u1', 'u2'],
      prompt: expect.stringMatching(/^Investigate these 3 alerts together:/),
    });
    expect(await checkbox(/db1 is slow/)).not.toBeChecked();
  });

  it('asks about one alert as its own page does', async () => {
    renderSection();
    expect(await screen.findByRole('list')).toBeInTheDocument();
    expect(investigate()).toBeDisabled();

    fireEvent.click(await checkbox(/db1 is slow/));
    fireEvent.click(investigate());

    expect(asked()).toMatchObject({
      alertRuleUids: ['u1'],
      prompt: expect.stringMatching(
        /^Investigate the alert "Slow" on the service "db1"\./
      ),
    });
  });

  it('shows the first 5, and the selected ones', async () => {
    getRules.mockResolvedValue(rulesOf(ruleWith(...services(7))));
    renderSection();

    expect(await rows()).toHaveLength(5);
    fireEvent.click(screen.getByRole('button', { name: 'Show all 7' }));
    expect(await rows()).toHaveLength(7);
    fireEvent.click(await checkbox(/db7 is slow/));
    fireEvent.click(screen.getByRole('button', { name: 'Show less' }));

    expect(await rows()).toHaveLength(6);
    expect(await checkbox(/db7 is slow/)).toBeChecked();
  });

  it('takes up to 10 alerts at a time', async () => {
    getRules.mockResolvedValue(rulesOf(ruleWith(...services(11))));
    renderSection();
    fireEvent.click(await screen.findByRole('button', { name: 'Show all 11' }));
    const boxes = await screen.findAllByRole('checkbox');
    boxes.slice(0, 10).forEach((box) => fireEvent.click(box));

    expect(boxes[10]).toBeDisabled();
    expect(boxes[0]).toBeEnabled();
    expect(
      screen.getByText('You can investigate up to 10 alerts at a time.')
    ).toBeInTheDocument();

    fireEvent.click(boxes[0]);
    expect(boxes[10]).toBeEnabled();
  });

  it('leaves out a selected alert that ended', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    getRules.mockResolvedValueOnce(rulesOf(ruleWith(...services(3))));
    getRules.mockResolvedValue(rulesOf(ruleWith(...services(2))));
    renderSection();
    fireEvent.click(await checkbox(/db2 is slow/));
    fireEvent.click(await checkbox(/db3 is slow/));
    expect(investigate()).toHaveTextContent('Investigate 2 alerts');

    await act(() => vi.advanceTimersByTimeAsync(30_000));

    expect(await rows()).toHaveLength(2);
    expect(investigate()).toHaveTextContent(/^Investigate$/);
  });

  it('links to the saved investigation of the same alert', async () => {
    getRules.mockResolvedValue(
      rulesOf(ruleWith(...services(2)), {
        ...ruleWith(alertOf('db3')),
        uid: 'u2',
      })
    );
    search.mockResolvedValue(
      found(
        { alertRuleUids: ['u1'], serviceNames: ['db9'], title: 'Elsewhere' },
        {
          alertRuleUids: ['u1'],
          serviceNames: ['db1'],
          title: 'Last time',
          investigationId: 'i2',
        }
      )
    );
    renderSection();

    const seen = await screen.findByText(/^Seen before:/);
    expect(seen).toHaveTextContent('Seen before: Last time');
    expect(within(seen).getByRole('link')).toHaveAttribute(
      'href',
      '/assistant/investigations/i2'
    );
    expect(screen.getByText(/^Seen on another service:/)).toHaveTextContent(
      'Seen on another service: Elsewhere'
    );
    const [first, second, third] = await rows();
    expect(first).toContainElement(seen);
    expect(second).toHaveTextContent('Elsewhere');
    expect(third).not.toHaveTextContent('Seen');
    expect(search).toHaveBeenCalledExactlyOnceWith(
      { alertRuleUids: ['u1', 'u2'], pageSize: 100 },
      expect.any(AbortSignal)
    );
  });

  it('says when nothing fires, and searches for nothing', async () => {
    getRules.mockResolvedValue(rulesOf(ruleWith()));
    renderSection();

    expect(
      screen.getByRole('status', { name: 'Loading the alerts' })
    ).toBeInTheDocument();
    expect(await screen.findByText('No alerts are firing')).toBeInTheDocument();
    expect(search).not.toHaveBeenCalled();
  });

  it('can load the alerts again after a failure', async () => {
    getRules.mockRejectedValueOnce(new Error('internal detail'));
    renderSection();

    expect(
      await screen.findByText('PMM could not load the alerts.')
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await rows()).toHaveLength(1);
  });

  it('waits for the silences, and does without them after a failure', async () => {
    let fail = (_: Error) => {};
    getSilenced.mockReturnValue(
      new Promise((_, reject) => {
        fail = reject;
      })
    );
    renderSection();
    await waitFor(() => expect(getRules).toHaveBeenCalled());
    await act(async () => {});
    expect(screen.queryByRole('listitem')).not.toBeInTheDocument();

    fail(new Error('failed'));

    expect(await rows()).toHaveLength(1);
  });
});
