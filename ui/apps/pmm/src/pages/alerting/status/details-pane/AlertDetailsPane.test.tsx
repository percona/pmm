import { fireEvent, render, screen } from '@testing-library/react';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { describe, expect, it, vi } from 'vitest';
import type { AlertRow } from '../AlertsPage.types';
import AlertDetailsPane from './AlertDetailsPane';

const alertIn = (state: 'Alerting' | 'Normal'): AlertRow => ({
  type: 'alert',
  id: 'a1',
  alertName: 'MySQL down',
  ruleName: 'MySQL down',
  state,
  nodeId: 'n1',
  serviceName: 'db1',
  summary: 'MySQL on db1 is down',
  labels: {},
  annotations: {},
  expression: 'up == 0',
  age: '1m',
  silenced: false,
  silencedBy: [],
  silencedAge: '-',
  rawAlert: { state, labels: {}, annotations: {} },
});

const renderPane = (
  alert: AlertRow,
  onInvestigate?: (alert: AlertRow) => void
) =>
  render(
    <TestWrapper>
      {wrapWithQueryProvider(
        <AlertDetailsPane
          alert={alert}
          onClose={vi.fn()}
          onInvestigate={onInvestigate}
          index={0}
          isFirst
          isLast
          hasPrevious={false}
          hasNext={false}
          next={vi.fn()}
          previous={vi.fn()}
        />
      )}
    </TestWrapper>
  );

describe('AlertDetailsPane', () => {
  it('offers to investigate an alert that fires', () => {
    const alert = alertIn('Alerting');
    const onInvestigate = vi.fn();
    renderPane(alert, onInvestigate);

    fireEvent.click(screen.getByRole('button', { name: 'Investigate' }));

    expect(onInvestigate).toHaveBeenCalledExactlyOnceWith(alert);
  });

  it.each<[string, AlertRow, (() => void) | undefined]>([
    ['the alert is normal', alertIn('Normal'), vi.fn()],
    ['there is no assistant', alertIn('Alerting'), undefined],
  ])('offers no investigation when %s', (_name, alert, onInvestigate) => {
    renderPane(alert, onInvestigate);

    expect(
      screen.getByRole('button', { name: 'Close details pane' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Investigate' })
    ).not.toBeInTheDocument();
  });
});
