/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { render, screen, within } from '@testing-library/react';
import { ThemeContextProvider, pmmThemeOptions } from '@percona/peak-ui';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { OmClusterRow, OmService } from '../../../types';
import { FleetAlertsCard } from './FleetAlertsCard';

const { useOmFiringAlerts, useOmAlertRules } = vi.hoisted(() => ({
  useOmFiringAlerts: vi.fn(),
  useOmAlertRules: vi.fn(),
}));

vi.mock('../../../alertHooks', () => ({ useOmFiringAlerts, useOmAlertRules }));

const ROWS = [
  {
    id: 'rs0',
    services: [{ service_name: 'mongo-1', service_id: 'id-1' } as OmService],
  } as OmClusterRow,
];

const NOW = Date.parse('2026-12-01T12:00:00Z');

const renderCard = () =>
  render(
    <ThemeContextProvider themeOptions={pmmThemeOptions}>
      <MemoryRouter>
        <FleetAlertsCard rows={ROWS} />
      </MemoryRouter>
    </ThemeContextProvider>
  );

const card = () => screen.getByTestId('om-fleet-alerts-card');

describe('FleetAlertsCard', () => {
  beforeEach(() => {
    useOmAlertRules.mockReturnValue({ data: undefined });
  });

  it('counts the firing alerts and links to Fired alerts', () => {
    useOmFiringAlerts.mockReturnValue({
      data: [
        {
          labels: { service_id: 'id-1', percona_alerting: '1' },
          startsAt: '2026-12-01T11:30:00Z',
        },
        {
          labels: { service_name: 'mongo-1' },
          startsAt: '2026-12-01T08:00:00Z',
        },
      ],
      dataUpdatedAt: NOW,
    });

    renderCard();

    expect(card()).toHaveTextContent('2firing alerts');
    expect(card()).toHaveTextContent('on 1 cluster');
    expect(card()).toHaveTextContent('1 from Percona templates · 1 custom');
    expect(card()).toHaveTextContent('+1 in the last hour');
    expect(screen.getByRole('link', { name: 'Review alerts' })).toHaveAttribute(
      'href',
      '/alerting/status'
    );
    expect(useOmAlertRules).toHaveBeenCalledWith(false);
  });

  it('splits the firing alerts by severity and colours the count by the worst', () => {
    useOmFiringAlerts.mockReturnValue({
      data: ['critical', 'error', 'warning'].map((severity) => ({
        labels: { service_id: 'id-1', severity },
        startsAt: '2026-12-01T08:00:00Z',
      })),
      dataUpdatedAt: NOW,
    });

    renderCard();

    expect(card()).toHaveTextContent('2 critical');
    expect(card()).toHaveTextContent('1 warning');
    expect(card()).not.toHaveTextContent('info');
    expect(
      within(card()).getByTestId('NotificationsActiveOutlinedIcon')
    ).toBeInTheDocument();
    expect(getComputedStyle(within(card()).getByText('3')).color).toBe(
      'rgb(180, 43, 33)'
    );
  });

  it('reads all clear with the rules watching, when nothing fires', () => {
    useOmFiringAlerts.mockReturnValue({ data: [], dataUpdatedAt: NOW });
    useOmAlertRules.mockReturnValue({
      data: [
        {
          rules: [
            {
              name: 'down',
              query: 'mongodb_up == 0',
              labels: { percona_alerting: '1' },
            },
          ],
        },
      ],
    });

    renderCard();

    expect(useOmAlertRules).toHaveBeenCalledWith(true);
    expect(card()).toHaveTextContent('0firing alerts');
    expect(card()).toHaveTextContent('1 MongoDB rule watching 1 cluster');
    expect(
      screen.getByRole('link', { name: 'Open alert rules' })
    ).toHaveAttribute('href', '/graph/alerting/list');
  });

  it('says there are no MongoDB rules, and links to the templates', () => {
    useOmFiringAlerts.mockReturnValue({ data: [], dataUpdatedAt: NOW });
    useOmAlertRules.mockReturnValue({ data: [] });

    renderCard();

    expect(card()).toHaveTextContent('No alerts set up for these clusters');
    expect(card()).toHaveTextContent(
      "Turn on alerts from PMM's MongoDB templates"
    );
    expect(
      screen.getByRole('link', { name: 'Create rules from templates' })
    ).toHaveAttribute('href', '/graph/alerting/alert-rule-templates');
  });

  it('says alerts are unavailable when a request fails', () => {
    useOmFiringAlerts.mockReturnValue({ isError: true, isLoadingError: true });

    renderCard();

    expect(card()).toHaveTextContent(
      "Couldn't load alerts. PMM tries again every 30 seconds."
    );
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('says alerts are unavailable when the rules fail and nothing fires', () => {
    useOmFiringAlerts.mockReturnValue({ data: [], dataUpdatedAt: NOW });
    useOmAlertRules.mockReturnValue({ isError: true, isLoadingError: true });

    renderCard();

    expect(card()).toHaveTextContent(
      "Couldn't load alerts. PMM tries again every 30 seconds."
    );
    expect(screen.queryByRole('link')).toBeNull();
  });

  it.each([
    { failed: 'an earlier rules request', alertsError: false },
    { failed: 'a later poll', alertsError: true },
  ])('keeps the firing count when $failed failed', ({ alertsError }) => {
    useOmFiringAlerts.mockReturnValue({
      data: [
        { labels: { service_id: 'id-1' }, startsAt: '2026-12-01T08:00:00Z' },
      ],
      dataUpdatedAt: NOW,
      isError: alertsError,
    });
    useOmAlertRules.mockReturnValue({
      isError: !alertsError,
      isLoadingError: !alertsError,
    });

    renderCard();

    expect(card()).toHaveTextContent('1firing alert');
    expect(card()).not.toHaveTextContent(
      "Couldn't load alerts. PMM tries again every 30 seconds."
    );
  });
});
