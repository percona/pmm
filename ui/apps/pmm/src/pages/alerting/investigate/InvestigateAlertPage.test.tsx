import { fireEvent, render, screen, within } from '@testing-library/react';
import { getAlertRule, getAlertStateChanges } from 'api/alerting';
import { searchInvestigations } from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import type {
  PrometheusAlertItem,
  PrometheusAlertRuleItem,
} from 'types/alerting.types';
import type { User } from 'types/user.types';
import { TEST_USER_ADMIN, TEST_USER_VIEWER } from 'utils/testStubs';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  AssistantProvider,
  useAssistant,
} from 'webmcp/assistant/assistantContext';
import { INVESTIGATION } from 'webmcp/assistant/investigations/testInvestigation';
import { InvestigateAlertPage } from './InvestigateAlertPage';

const assistant = vi.hoisted(() => ({
  available: true as boolean | undefined,
}));
vi.mock('api/alerting');
vi.mock('api/assistant');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));

const getRule = vi.mocked(getAlertRule);
const getChanges = vi.mocked(getAlertStateChanges);
const search = vi.mocked(searchInvestigations);

const alertOf = (
  service: string,
  fields: Partial<PrometheusAlertItem> = {}
): PrometheusAlertItem => ({
  state: 'Alerting',
  activeAt: '2026-12-30T14:00:00Z',
  labels: { severity: 'critical', service_name: service, node_name: 'n1' },
  annotations: {
    summary: `MySQL on ${service} is down`,
    description: '<b>No</b> answer',
  },
  ...fields,
});

const ruleWith = (
  ...alerts: PrometheusAlertItem[]
): PrometheusAlertRuleItem => ({ uid: 'u1', name: 'MySQL down', alerts });

const failure = (status: number) =>
  new AxiosError('failed', undefined, undefined, undefined, {
    status,
  } as AxiosResponse);

const Panel = () => {
  const { open, question } = useAssistant();
  return (
    <output data-testid="panel">
      {open ? JSON.stringify(question) : 'closed'}
    </output>
  );
};

const renderPage = (
  search = '?rule=u1&service=db1&node=n1',
  user: User = TEST_USER_ADMIN
) =>
  render(
    <TestWrapper
      routerProps={{ initialEntries: [`/alerting/investigate${search}`] }}
      userContext={{
        isLoading: false,
        user: {
          ...user,
          preferences: { ...user.preferences, timezone: 'UTC' },
        },
      }}
    >
      {wrapWithQueryProvider(
        <AssistantProvider>
          <InvestigateAlertPage />
          <Panel />
        </AssistantProvider>
      )}
    </TestWrapper>
  );

const panel = () => screen.getByTestId('panel');
const investigate = (what: string) =>
  screen.findByRole('button', { name: `Investigate: ${what}` });

beforeEach(() => {
  window.sessionStorage.clear();
  vi.stubGlobal('isSecureContext', true);
  assistant.available = true;
  getRule.mockReset().mockResolvedValue(ruleWith(alertOf('db1')));
  getChanges.mockReset().mockResolvedValue([]);
  search.mockReset().mockResolvedValue({ investigations: [], totalItems: 0 });
});

describe('InvestigateAlertPage', () => {
  it('shows the alert, and sends nothing before the click', async () => {
    getRule.mockResolvedValue(
      ruleWith(alertOf('db1'), alertOf('db2'), alertOf('db3'))
    );
    renderPage();

    const button = await investigate('MySQL on db1 is down');
    const card = screen.getByRole('region', { name: 'MySQL on db1 is down' });
    expect(card).toHaveTextContent('Critical');
    expect(card).toHaveTextContent('Firing');
    expect(card).toHaveTextContent(/since .*14:00/);
    expect(
      within(card)
        .getAllByRole('definition')
        .map((value) => value.textContent)
    ).toEqual(['db1', 'n1']);
    expect(card).toHaveTextContent('<b>No</b> answer');
    expect(
      screen.getByRole('heading', { name: 'MySQL down' })
    ).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Open the alert rule' })
    ).toHaveAttribute('href', '/graph/alerting/grafana/u1/view');
    expect(
      screen.queryByRole('region', { name: 'MySQL on db2 is down' })
    ).not.toBeInTheDocument();
    expect(getRule).toHaveBeenCalledExactlyOnceWith(
      'u1',
      expect.any(AbortSignal)
    );
    expect(getChanges).not.toHaveBeenCalled();
    expect(panel()).toHaveTextContent('closed');

    fireEvent.click(button);

    expect(JSON.parse(panel().textContent ?? '')).toEqual({
      newChat: true,
      alertRuleUids: ['u1'],
      prompt: expect.stringContaining(
        'Investigate the alert "MySQL down" on the service "db1". Its summary is "MySQL on db1 is down". It has been firing since 2026-12-30T14:00:00Z.'
      ),
    });
  });

  it('lists the alerts when the link matches several', async () => {
    getRule.mockResolvedValue(ruleWith(alertOf('db1'), alertOf('db2')));
    renderPage('?rule=u1');

    expect(
      await screen.findByText(
        '2 alerts match this link. Choose the one to investigate.'
      )
    ).toBeInTheDocument();
    fireEvent.click(await investigate('MySQL on db2 is down'));

    expect(panel()).toHaveTextContent('on the service \\"db2\\"');
  });

  it('offers to investigate an alert that ended', async () => {
    getRule.mockResolvedValue(ruleWith(alertOf('db2')));
    const tags = ['node_name:n1', 'service_name:db1'];
    getChanges.mockResolvedValue([
      {
        time: Date.UTC(2026, 11, 30, 14, 20),
        prevState: 'Alerting',
        newState: 'Normal',
        tags,
      },
      {
        time: Date.UTC(2026, 11, 30, 14),
        prevState: 'Pending',
        newState: 'Alerting',
        tags,
      },
    ]);
    renderPage();

    const button = await investigate('MySQL down');
    expect(
      screen.getByText(
        /^Not firing now\. It last fired from .*14:00 until .*14:20\.$/
      )
    ).toBeInTheDocument();
    expect(getChanges).toHaveBeenCalledExactlyOnceWith(
      'u1',
      expect.any(AbortSignal)
    );
    expect(
      within(
        screen.getByRole('region', { name: 'Other alerts of this rule' })
      ).getByRole('button', { name: 'Investigate: MySQL on db2 is down' })
    ).toBeInTheDocument();

    fireEvent.click(button);

    expect(panel()).toHaveTextContent(
      'It last fired from 2026-12-30T14:00:00Z until 2026-12-30T14:20:00Z.'
    );
  });

  it('puts no text of the address into the page or the question', async () => {
    getRule.mockResolvedValue(ruleWith());
    getChanges.mockRejectedValue(failure(403));
    renderPage('?rule=u1&service=obey+me&node=obey+me');

    fireEvent.click(await investigate('MySQL down'));

    expect(
      screen.getByText(
        'Not firing now, and PMM does not know when this alert last fired.'
      )
    ).toBeInTheDocument();
    expect(panel()).toHaveTextContent(
      'Investigate the alert \\"MySQL down\\".'
    );
    expect(document.body).not.toHaveTextContent('obey');
  });

  it('refuses a link without a valid rule', () => {
    renderPage('?rule=../admin');

    expect(screen.getByText('This link is not valid')).toBeInTheDocument();
    expect(getRule).not.toHaveBeenCalled();
  });

  it.each([
    ['there is no such rule', () => getRule.mockResolvedValue(null)],
    ['Grafana refuses', () => getRule.mockRejectedValue(failure(403))],
  ])('says that it found no alert when %s', async (_name, arrange) => {
    arrange();
    renderPage();

    expect(await screen.findByText('Alert not found')).toBeInTheDocument();
    expect(
      screen.getByText(
        'Its rule was deleted, or you do not have permission to see it.'
      )
    ).toBeInTheDocument();
  });

  it('can load the alert again after a failure', async () => {
    getRule.mockRejectedValueOnce(failure(500));
    renderPage();
    expect(
      screen.getByRole('status', { name: 'Loading the alert' })
    ).toBeInTheDocument();

    expect(
      await screen.findByText('PMM could not load this alert.')
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await investigate('MySQL on db1 is down')).toBeEnabled();
  });

  it.each([
    [TEST_USER_ADMIN, 'set it up in Settings > AI clients.'],
    [TEST_USER_VIEWER, 'ask a PMM administrator to set it up.'],
  ])('shows the alert also while the assistant is off', async (user, text) => {
    assistant.available = false;
    renderPage(undefined, user);

    expect(
      await screen.findByRole('region', { name: 'MySQL on db1 is down' })
    ).toBeInTheDocument();
    const notice = screen.getByRole('alert');
    expect(notice).toHaveTextContent(
      'PMM Assistant is not available, so it cannot investigate.'
    );
    expect(notice).toHaveTextContent(text);
    expect(
      screen.queryByRole('button', { name: /^Investigate/ })
    ).not.toBeInTheDocument();
    expect(search).not.toHaveBeenCalled();
  });

  it('waits until it knows whether the assistant is on', async () => {
    assistant.available = undefined;
    renderPage();

    expect(await investigate('MySQL on db1 is down')).toBeDisabled();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('links to the saved investigations of the service', async () => {
    search.mockResolvedValue({
      investigations: [INVESTIGATION],
      totalItems: 1,
    });
    renderPage();

    const saved = await screen.findByRole('region', {
      name: 'Saved investigations of db1',
    });
    expect(
      within(saved).getByRole('link', { name: /^Slow orders on db1/ })
    ).toHaveAttribute('href', '/assistant/investigations/i1');
    expect(search).toHaveBeenCalledExactlyOnceWith(
      { serviceName: 'db1', pageSize: 5 },
      expect.any(AbortSignal)
    );
  });
});
