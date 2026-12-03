import { fireEvent, render, screen } from '@testing-library/react';
import { describe, it, expect } from 'vitest';
import { createTheme, ThemeProvider } from '@mui/material/styles';
import { RealtimeSessionStatus } from 'types/rta.types';
import type { SessionRow } from '../SessionsTable.types';
import SessionStatus from './SessionStatus';
import { Messages } from './SessionStatus.messages';

const row = (overrides: Partial<SessionRow>): SessionRow => ({
  sessionId: 'service-1',
  sessionName: 'Service 1',
  type: 'service',
  startTime: new Date().toISOString(),
  status: RealtimeSessionStatus.error,
  serviceSessions: [],
  ...overrides,
});

const renderStatus = (session: SessionRow) =>
  render(
    <ThemeProvider theme={createTheme({ palette: { mode: 'light' } })}>
      <SessionStatus session={session} />
    </ThemeProvider>
  );

describe('SessionStatus', () => {
  it('explains an error with the reason the agent reported', async () => {
    renderStatus(
      row({
        statusMessage:
          'Real-Time Analytics is not supported for this instance: performance_schema is disabled',
      })
    );

    expect(screen.getByText('Error')).toBeInTheDocument();
    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      'performance_schema is disabled'
    );
  });

  it('shows a bare error when the agent sent no reason', () => {
    renderStatus(row({}));

    expect(screen.getByText('Error')).toBeInTheDocument();
    expect(
      screen.queryByTestId('session-status-message')
    ).not.toBeInTheDocument();
  });

  it('flags a running session that cannot collect everything', async () => {
    renderStatus(
      row({
        status: RealtimeSessionStatus.running,
        statusMessage:
          'The wait/lock/metadata/sql/mdl instrument is disabled, so metadata lock waits cannot be detected.',
      })
    );

    expect(screen.getByText(/Running for/)).toBeInTheDocument();
    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent('some details cannot be collected');
    expect(tooltip).toHaveTextContent('wait/lock/metadata/sql/mdl');
  });

  it('keeps a healthy running session plain', () => {
    renderStatus(row({ status: RealtimeSessionStatus.running }));

    expect(screen.getByText(/Running for/)).toBeInTheDocument();
    expect(
      screen.queryByTestId('session-status-message')
    ).not.toBeInTheDocument();
  });
});

describe('SessionStatus warnings', () => {
  it('lists each finding apart in a scrollable tooltip', async () => {
    renderStatus(
      row({
        status: RealtimeSessionStatus.running,
        statusMessage:
          'The events_statements_current consumer is disabled, so rows examined are not collected.\nThe wait/lock/metadata/sql/mdl instrument is disabled, so metadata lock waits cannot be detected.',
      })
    );

    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const content = await screen.findByTestId('session-status-message-tooltip');
    const items = content.querySelectorAll('li');
    expect(items).toHaveLength(2);
    expect(items[0]).toHaveTextContent('events_statements_current');
    expect(items[1]).toHaveTextContent('wait/lock/metadata/sql/mdl');
    expect(content).toHaveStyle({ overflowY: 'auto' });
  });
});

describe('SessionStatus cluster', () => {
  it('flags a running cluster whose services cannot collect everything', async () => {
    renderStatus(
      row({
        type: 'cluster',
        status: RealtimeSessionStatus.running,
        statusMessage:
          'mysql-2: The wait/lock/metadata/sql/mdl instrument is disabled, so metadata lock waits cannot be detected.',
      })
    );

    expect(screen.getByText(/Running for/)).toBeInTheDocument();
    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent(
      'some details cannot be collected from these services'
    );
    expect(tooltip).toHaveTextContent(
      'mysql-2: The wait/lock/metadata/sql/mdl'
    );
  });
});

describe('SessionStatus partially running cluster', () => {
  const service = (
    sessionName: string,
    status: RealtimeSessionStatus,
    statusMessage?: string
  ) => row({ sessionId: sessionName, sessionName, status, statusMessage });

  const cluster = (
    serviceSessions: SessionRow[],
    status: RealtimeSessionStatus
  ) =>
    row({
      sessionId: 'cluster-1',
      sessionName: 'cluster-1',
      type: 'cluster',
      status,
      serviceSessions,
    });

  it('counts the running services and lists every service status', async () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.running),
          service('mysql-2', RealtimeSessionStatus.running),
          service(
            'mysql-3',
            RealtimeSessionStatus.error,
            'performance_schema is disabled'
          ),
        ],
        RealtimeSessionStatus.error
      )
    );

    expect(screen.getByText('2 of 3 running')).toBeInTheDocument();
    expect(screen.queryByText('Unspecified')).not.toBeInTheDocument();
    expect(screen.getByTestId('session-status-alert-icon')).toBeInTheDocument();

    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const content = await screen.findByTestId('session-status-message-tooltip');
    expect(content).toHaveTextContent('Session status of each service');
    const items = content.querySelectorAll(':scope > ul > li');
    expect(items).toHaveLength(3);
    expect(items[0]).toHaveTextContent('mysql-1: Running');
    expect(items[1]).toHaveTextContent('mysql-2: Running');
    expect(items[2]).toHaveTextContent('mysql-3: Error');
    expect(items[2]).toHaveTextContent('performance_schema is disabled');
  });

  it('raises the alert icon for a Down service', () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.running),
          service('mysql-2', RealtimeSessionStatus.down),
        ],
        RealtimeSessionStatus.down
      )
    );

    expect(screen.getByText('1 of 2 running')).toBeInTheDocument();
    expect(screen.getByTestId('session-status-alert-icon')).toBeInTheDocument();
  });

  it('shows the info icon instead of the alert icon when the other services are only Unspecified', async () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.running),
          service('mysql-2', RealtimeSessionStatus.unspecified),
        ],
        RealtimeSessionStatus.unspecified
      )
    );

    expect(screen.getByText('1 of 2 running')).toBeInTheDocument();
    expect(
      screen.queryByTestId('session-status-alert-icon')
    ).not.toBeInTheDocument();
    expect(screen.getByTestId('session-status-info-icon')).toBeInTheDocument();

    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const content = await screen.findByTestId('session-status-message-tooltip');
    const items = content.querySelectorAll(':scope > ul > li');
    expect(items[0]).not.toHaveTextContent(Messages.agentUnreachable);
    expect(items[1]).toHaveTextContent('mysql-2: Unspecified');
    expect(items[1]).toHaveTextContent(Messages.agentUnreachable);
  });

  it('explains an Unspecified service and keeps the reason its agent sent', async () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.running),
          service(
            'mysql-2',
            RealtimeSessionStatus.unspecified,
            'agent is restarting'
          ),
        ],
        RealtimeSessionStatus.unspecified
      )
    );

    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const content = await screen.findByTestId('session-status-message-tooltip');
    const items = content.querySelectorAll(':scope > ul > li');
    const findings = items[1].querySelectorAll('li');
    expect(findings).toHaveLength(2);
    expect(findings[0]).toHaveTextContent(Messages.agentUnreachable);
    expect(findings[1]).toHaveTextContent('agent is restarting');
  });

  it('names the most severe status for screen readers', () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.running),
          service('mysql-2', RealtimeSessionStatus.unspecified),
          service('mysql-3', RealtimeSessionStatus.down),
        ],
        RealtimeSessionStatus.down
      )
    );

    expect(screen.getByRole('img', { name: 'Down' })).toBe(
      screen.getByTestId('session-status-alert-icon')
    );
  });

  it('names an Unspecified cluster for screen readers', () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.running),
          service('mysql-2', RealtimeSessionStatus.unspecified),
        ],
        RealtimeSessionStatus.unspecified
      )
    );

    expect(screen.getByRole('img', { name: 'Unspecified' })).toBe(
      screen.getByTestId('session-status-info-icon')
    );
  });

  it('prefers the alert icon when an Error service sits next to an Unspecified one', () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.unspecified),
          service('mysql-2', RealtimeSessionStatus.error),
        ],
        RealtimeSessionStatus.error
      )
    );

    expect(screen.getByTestId('session-status-alert-icon')).toBeInTheDocument();
    expect(
      screen.queryByTestId('session-status-info-icon')
    ).not.toBeInTheDocument();
  });

  it('counts zero when no service runs', () => {
    renderStatus(
      cluster(
        [
          service('mysql-1', RealtimeSessionStatus.error),
          service('mysql-2', RealtimeSessionStatus.down),
        ],
        RealtimeSessionStatus.error
      )
    );

    expect(screen.getByText('0 of 2 running')).toBeInTheDocument();
    expect(screen.getByTestId('session-status-alert-icon')).toBeInTheDocument();
  });
});

describe('SessionStatus alert icon', () => {
  it('flags an Error service', () => {
    renderStatus(row({ status: RealtimeSessionStatus.error }));

    expect(screen.getByTestId('session-status-alert-icon')).toBeInTheDocument();
  });

  it('flags a Down service', () => {
    renderStatus(row({ status: RealtimeSessionStatus.down }));

    expect(screen.getByTestId('session-status-alert-icon')).toBeInTheDocument();
  });

  it('leaves the icon of a standalone session unnamed, since its status is visible text', () => {
    renderStatus(row({ status: RealtimeSessionStatus.error }));

    expect(screen.getByTestId('session-status-alert-icon')).not.toHaveAttribute(
      'aria-label'
    );
  });

  it('gives an Unspecified service the info icon, not the alert icon', () => {
    renderStatus(row({ status: RealtimeSessionStatus.unspecified }));

    expect(screen.getByText('Unspecified')).toBeInTheDocument();
    expect(
      screen.queryByTestId('session-status-alert-icon')
    ).not.toBeInTheDocument();
    expect(screen.getByTestId('session-status-info-icon')).toBeInTheDocument();
  });

  it('keeps the info icon off Error, Down and Running sessions', () => {
    for (const status of [
      RealtimeSessionStatus.error,
      RealtimeSessionStatus.down,
      RealtimeSessionStatus.running,
    ]) {
      const { unmount } = renderStatus(row({ status }));

      expect(
        screen.queryByTestId('session-status-info-icon')
      ).not.toBeInTheDocument();
      unmount();
    }
  });
});

describe('SessionStatus Unspecified tooltip', () => {
  it("explains that PMM can't reach the service's agent", async () => {
    renderStatus(row({ status: RealtimeSessionStatus.unspecified }));

    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const content = await screen.findByTestId('session-status-message-tooltip');
    expect(content).toHaveTextContent(Messages.agentUnreachable);
    expect(content.querySelector('ul')).toBeNull();
  });

  it('adds the reason the agent reported under the explanation', async () => {
    renderStatus(
      row({
        status: RealtimeSessionStatus.unspecified,
        statusMessage: 'agent is restarting',
      })
    );

    fireEvent.mouseOver(screen.getByTestId('session-status-message'));

    const content = await screen.findByTestId('session-status-message-tooltip');
    expect(content).toHaveTextContent(Messages.agentUnreachable);
    expect(content.querySelectorAll('li')).toHaveLength(1);
    expect(content.querySelector('li')).toHaveTextContent(
      'agent is restarting'
    );
  });
});
