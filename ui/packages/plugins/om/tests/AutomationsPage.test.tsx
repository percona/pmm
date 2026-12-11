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

import { fireEvent, render, screen } from '@testing-library/react';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { browserTimezone } from '@pmm-extensions/framework';
import { AutomationsPage } from '../src/AutomationsPage';
import { ADMIN_REQUIRED } from '../src/components/AdminAction';
import { asReadOnlyReader } from './auth';
import type { OmGetBootstrapRunResponse } from '../src/types';

const { useOmBootstrapRuns } = vi.hoisted(() => ({
  useOmBootstrapRuns: vi.fn(),
}));

vi.mock('../src/inventoryHooks', () => ({
  useOmBootstrapRuns,
  useOmInventoryHosts: () => ({ data: [] }),
}));
// The header is what these tests read; the Scans tab's content has its own suite.
vi.mock('../src/AutomationsScansTab', () => ({
  AutomationsScansTab: () => null,
}));

const NOW = '2026-10-06T12:00:00Z';
const RECENT = '2026-10-06T09:45:00Z';
const OLD = '2026-09-13T14:57:01Z';

const run = (
  run_id: string,
  started_at: string
): OmGetBootstrapRunResponse => ({
  run_id,
  status: 'succeeded',
  hosts: [],
  run_steps: [],
  replica_set_name: `rs-${run_id}`,
  mongodb_version: '8.0.4',
  started_at,
  finished_at: started_at.replace(':00Z', ':40Z'),
  cancel_requested: false,
});

const hover = (iso: string) =>
  `${new Date(iso).toLocaleString()} (${browserTimezone()})`;

describe('AutomationsPage installs', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(NOW));
    useOmBootstrapRuns.mockReturnValue({
      data: [run('recent', RECENT), run('old', OLD)],
      isLoading: false,
      error: null,
    });
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('shows an install from this week as relative time, with the zone on hover', () => {
    const cell = screen.getByTitle(hover(RECENT));
    expect(cell).toHaveTextContent('2 hours ago');
    expect(cell.closest('td')).toHaveStyle({ whiteSpace: 'nowrap' });
  });

  it('shows an older install as a local date and time, with the zone on hover', () => {
    expect(screen.getByTitle(hover(OLD))).toHaveTextContent(
      new Date(OLD).toLocaleString()
    );
  });

  it('never renders the old fixed yyyy-MM-dd HH:mm:ss format', () => {
    expect(
      screen.queryByText(/\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}/)
    ).toBeNull();
  });
});

describe('AutomationsPage status chip', () => {
  it('says why a run is failing on hover, while it still rolls back', async () => {
    useOmBootstrapRuns.mockReturnValue({
      data: [
        {
          ...run('failing', RECENT),
          status: 'running',
          finished_at: null,
          hosts: [
            {
              host: 'node03',
              steps: [
                {
                  name: 'start_service',
                  status: 'failed',
                  attempt_count: 2,
                  detail:
                    'Starting mongod: Failed\nError setting up listener: setup bind (task history 7)',
                },
              ],
              rollback_steps: [
                { name: 'stop_service', status: 'running', attempt_count: 1 },
              ],
              finalize_steps: [],
            },
          ],
        },
      ],
      isLoading: false,
      error: null,
    });
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );

    fireEvent.mouseOver(screen.getByText('Running'));

    const tooltip = await screen.findByRole('tooltip');
    expect(
      [...tooltip.querySelectorAll('div')]
        .filter((line) => line.childElementCount === 0)
        .map((line) => line.textContent)
    ).toEqual([
      'Rolling back.',
      'Why: Error setting up listener: setup bind (on node03)',
    ]);
  });

  it('says an aborted run is rolling back before it has any reason to show', async () => {
    useOmBootstrapRuns.mockReturnValue({
      data: [
        {
          ...run('aborted', RECENT),
          status: 'running',
          finished_at: null,
          cancel_requested: true,
          hosts: [
            {
              host: 'node03',
              steps: [
                { name: 'pre_check', status: 'succeeded', attempt_count: 1 },
              ],
              rollback_steps: [
                { name: 'stop_service', status: 'running', attempt_count: 1 },
              ],
              finalize_steps: [],
            },
          ],
        },
      ],
      isLoading: false,
      error: null,
    });
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );

    fireEvent.mouseOver(screen.getByText('Running'));

    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      'Rolling back.'
    );
  });

  it('takes keyboard focus, and stops saying rolling back once a rollback step is out of retries', async () => {
    useOmBootstrapRuns.mockReturnValue({
      data: [
        {
          ...run('stuck', RECENT),
          status: 'running',
          finished_at: null,
          hosts: [
            {
              host: 'node03',
              steps: [
                {
                  name: 'start_service',
                  status: 'failed',
                  attempt_count: 2,
                  detail:
                    'Error setting up listener: setup bind (task history 7)',
                },
              ],
              rollback_steps: [
                {
                  name: 'remove_data',
                  status: 'failed',
                  attempt_count: 2,
                  detail: 'rm: Device or resource busy (task history 8)',
                },
              ],
              finalize_steps: [],
            },
          ],
        },
      ],
      isLoading: false,
      error: null,
    });
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );
    const chip = screen.getByText('Running').closest('.MuiChip-root');
    expect(chip).toHaveAttribute('tabindex', '0');

    fireEvent.mouseOver(screen.getByText('Running'));

    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent(
      'Rollback failed: rm: Device or resource busy (on node03)'
    );
    expect(tooltip).not.toHaveTextContent('Rolling back');
  });

  it('stops saying rolling back once a rollback step is out of retries, even with no detail', async () => {
    useOmBootstrapRuns.mockReturnValue({
      data: [
        {
          ...run('stuck', RECENT),
          status: 'running',
          finished_at: null,
          hosts: [
            {
              host: 'node03',
              steps: [
                {
                  name: 'start_service',
                  status: 'failed',
                  attempt_count: 2,
                  detail:
                    'Error setting up listener: setup bind (task history 7)',
                },
              ],
              rollback_steps: [
                { name: 'remove_data', status: 'failed', attempt_count: 2 },
              ],
              finalize_steps: [],
            },
          ],
        },
      ],
      isLoading: false,
      error: null,
    });
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );

    fireEvent.mouseOver(screen.getByText('Running'));

    const tooltip = await screen.findByRole('tooltip');
    expect(tooltip).toHaveTextContent(
      'Why: Error setting up listener: setup bind (on node03)'
    );
    expect(tooltip).not.toHaveTextContent('Rolling back');
  });
});

describe('AutomationsPage header', () => {
  const NodesProbe = () => {
    const { pathname, search } = useLocation();
    return <output data-testid="location">{`${pathname}${search}`}</output>;
  };

  beforeEach(() => {
    useOmBootstrapRuns.mockReturnValue({
      data: [run('recent', RECENT)],
      isLoading: false,
      error: null,
    });
  });

  it.each(['installs', 'scans'])(
    'offers Install MongoDB as the primary action on the %s tab',
    (tab) => {
      render(
        <MemoryRouter initialEntries={[`/operations/automations?tab=${tab}`]}>
          <AutomationsPage />
        </MemoryRouter>
      );

      expect(screen.getByRole('link', { name: 'Install MongoDB' })).toHaveClass(
        'MuiButton-contained'
      );
    }
  );

  it('opens Nodes filtered to the nodes with nothing monitored on them', () => {
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <Routes>
          <Route path="/operations/automations" element={<AutomationsPage />} />
          <Route path="/operations/nodes" element={<NodesProbe />} />
        </Routes>
      </MemoryRouter>
    );

    fireEvent.click(screen.getByRole('link', { name: 'Install MongoDB' }));

    expect(screen.getByTestId('location')).toHaveTextContent(
      '/operations/nodes?filter=unmonitored'
    );
  });

  it('disables Install MongoDB for a reader who may not act, and says why', () => {
    asReadOnlyReader();
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );

    const install = screen.getByRole('link', { name: 'Install MongoDB' });
    expect(install).toHaveAttribute('aria-disabled', 'true');
    expect(install).toHaveAccessibleDescription(ADMIN_REQUIRED);
  });

  it('does not tell a reader who may not act to start an install', () => {
    asReadOnlyReader();
    useOmBootstrapRuns.mockReturnValue({
      data: [],
      isLoading: false,
      error: null,
    });
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );

    expect(screen.getByText(/come back to what it did\.$/)).toBeInTheDocument();
    expect(screen.queryByText(/Start one from a node/)).toBeNull();
  });
});
