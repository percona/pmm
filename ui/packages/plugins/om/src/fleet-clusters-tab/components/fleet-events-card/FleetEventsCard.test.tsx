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

import { render, screen } from '@testing-library/react';
import { ThemeContextProvider, pmmThemeOptions } from '@percona/peak-ui';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { OmApiError } from '../../../api';
import { toClusterRows } from '../../../topology';
import {
  cluster,
  inventoryService,
  service,
  topology,
} from '../../../../tests/fixtures';
import { FleetEventsCard } from './FleetEventsCard';

const hooks = vi.hoisted(() => ({
  useOmInventoryRuns: vi.fn(),
  useOmInventoryServices: vi.fn(),
  useOmBootstrapRuns: vi.fn(),
}));

vi.mock('../../../inventoryHooks', () => hooks);

const NOW = Date.parse('2026-11-30T12:00:00Z');

const ROWS = toClusterRows(
  topology([
    {
      env_name: 'production',
      clusters: [
        cluster({
          name: 'reporting',
          services: [
            service({
              service_name: 'rpt-1',
              service_id: 'rpt-1-id',
              host: 'rpt-1.eu',
            }),
            service({
              service_name: 'rpt-2',
              service_id: 'rpt-2-id',
              host: 'rpt-2.eu',
            }),
          ],
        }),
      ],
    },
  ])
);

const loaded = (data: unknown) => ({
  data,
  isLoadingError: false,
  dataUpdatedAt: NOW,
});

const RESTARTED = inventoryService({
  server_running: true,
  uptime_seconds: 3600,
  installed_version: '8.0.4',
  running_version: '8.0.3',
});

const FAILING = inventoryService({
  service_id: 'rpt-2-id',
  node_id: 'n2',
  freshness: {
    first_seen_at: '2026-11-01T00:00:00Z',
    last_success_at: '2026-11-30T08:00:00Z',
    failing_since: '2026-11-30T09:00:00Z',
    consecutive_failures: 2,
  },
});

const renderCard = () =>
  render(
    <ThemeContextProvider themeOptions={pmmThemeOptions}>
      <MemoryRouter>
        <FleetEventsCard rows={ROWS} />
      </MemoryRouter>
    </ThemeContextProvider>
  );

const card = () => screen.getByTestId('om-fleet-events-card');

describe('FleetEventsCard', () => {
  beforeEach(() => {
    hooks.useOmInventoryRuns.mockReturnValue(loaded([]));
    hooks.useOmInventoryServices.mockReturnValue(loaded([RESTARTED, FAILING]));
    hooks.useOmBootstrapRuns.mockReturnValue(loaded([]));
  });

  it('summarises the week and links to the scan history', () => {
    renderCard();

    expect(card()).toHaveTextContent('1event on 1 cluster · 7 days');
    expect(card()).toHaveTextContent('1 state change');
    expect(card()).toHaveTextContent('1 member failing scans now');
    expect(card()).toHaveTextContent('1 member waiting for a restart');
    expect(card()).not.toHaveTextContent('last 100 scans');
    expect(card()).toHaveTextContent(
      'Latest: reporting in production · mongod restarted, running 8.0.3 · 2h ago'
    );
    expect(
      screen.getByRole('link', { name: 'Open scan history' })
    ).toHaveAttribute('href', '/automations?tab=scans&period=week');
  });

  it('reads a quiet week without the member lines', () => {
    hooks.useOmInventoryServices.mockReturnValue(loaded([]));

    renderCard();

    expect(card()).toHaveTextContent('0events · 7 days');
    expect(card()).not.toHaveTextContent('failing scans');
    expect(card()).not.toHaveTextContent('restart');
    expect(card()).not.toHaveTextContent('Latest');
  });

  it('says when the week has more scans than one page holds', () => {
    hooks.useOmInventoryRuns.mockReturnValue(
      loaded(
        Array.from({ length: 100 }, (_, i) => ({
          run_id: `run-${i}`,
          status: 'RUN_STATUS_SUCCESS',
          start_time: new Date(NOW - (i + 1) * 3600e3).toISOString(),
          scope: [],
        }))
      )
    );

    renderCard();

    expect(card()).toHaveTextContent(
      "PMM checks only the latest 100 scans, so failed scans older than 4d 4h aren't counted."
    );
  });

  it('says when the week has more install runs than one page holds', () => {
    hooks.useOmBootstrapRuns.mockReturnValue(
      loaded(
        Array.from({ length: 100 }, (_, i) => ({
          run_id: `install-${i}`,
          status: 'succeeded',
          replica_set_name: 'rs-other',
          mongodb_version: '8.0',
          started_at: new Date(NOW - (i + 1) * 3600e3).toISOString(),
          hosts: [],
        }))
      )
    );

    renderCard();

    expect(card()).toHaveTextContent(
      "PMM loads only the latest 100 installs, so installs older than 4d 4h aren't counted."
    );
  });

  it('says it needs PMM Extensions when pmm-managed has none set up', () => {
    hooks.useOmInventoryServices.mockReturnValue({
      data: undefined,
      isLoadingError: true,
      error: new OmApiError(400, 'PMM Extensions is not configured', 9),
    });

    renderCard();

    expect(card()).toHaveTextContent(
      'Set up PMM Extensions to see scan history.'
    );
    expect(card()).not.toHaveTextContent('events');
    expect(screen.queryByRole('link')).toBeNull();
  });

  it('says the history is unavailable when PMM Extensions rejects a request', () => {
    hooks.useOmInventoryRuns.mockReturnValue({
      data: undefined,
      isLoadingError: true,
      error: new OmApiError(400, 'limit: must be at most 100', 3),
    });

    renderCard();

    expect(card()).toHaveTextContent(
      "Couldn't load scan history. PMM tries again every minute."
    );
    expect(card()).not.toHaveTextContent('PMM Extensions');
  });

  it('counts the rest when only the install history fails', () => {
    hooks.useOmBootstrapRuns.mockReturnValue({
      data: undefined,
      isLoadingError: true,
      error: new OmApiError(502, 'Bad gateway'),
    });

    renderCard();

    expect(card()).toHaveTextContent('1event on 1 cluster · 7 days');
    expect(card()).toHaveTextContent(
      "Couldn't load install history, so installs aren't counted. PMM tries again every minute."
    );
  });

  it('says the history is unavailable on any other failure', () => {
    hooks.useOmInventoryRuns.mockReturnValue({
      data: undefined,
      isLoadingError: true,
      error: new OmApiError(502, 'Bad gateway'),
    });

    renderCard();

    expect(card()).toHaveTextContent(
      "Couldn't load scan history. PMM tries again every minute."
    );
    expect(card()).not.toHaveTextContent('PMM Extensions');
  });

  it('shows no count while loading', () => {
    hooks.useOmInventoryRuns.mockReturnValue({
      data: undefined,
      isLoadingError: false,
    });

    renderCard();

    expect(card()).not.toHaveTextContent('events');
    expect(screen.queryByRole('link')).toBeNull();
  });
});
