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
import type { OmGetBootstrapRunResponse, OmOperation } from '../src/types';

const { useOmBootstrapRuns, useOmOperations } = vi.hoisted(() => ({
  useOmBootstrapRuns: vi.fn(),
  useOmOperations: vi.fn(),
}));

vi.mock('../src/inventoryHooks', () => ({ useOmBootstrapRuns }));
// Keeps the real isOperationProgressing the Installs tab reads; only the list is mocked.
vi.mock('../src/operationHooks', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useOmOperations,
}));
// The header is what these tests read; the Scans tab's content has its own suite.
vi.mock('../src/AutomationsScansTab', () => ({
  AutomationsScansTab: () => null,
}));

const NOW = '2026-10-06T12:00:00Z';
const RECENT = '2026-10-06T09:45:00Z';
const OLD = '2026-09-13T14:57:01Z';

const run = (id: string, started_at: string): OmGetBootstrapRunResponse => ({
  run_id: `run-${id}`,
  status: 'succeeded',
  hosts: [],
  run_steps: [],
  replica_set_name: `rs-${id}`,
  mongodb_version: '8.0.4',
  started_at,
  finished_at: started_at.replace(':00Z', ':40Z'),
  cancel_requested: false,
});

const installOp = (id: string, started_at: string): OmOperation => ({
  id,
  kind: 'install',
  kind_version: 1,
  status: 'succeeded',
  version: 1,
  params_revision: 1,
  trigger: 'user',
  created_at: started_at,
  started_at,
  finished_at: started_at.replace(':00Z', ':40Z'),
  residual_hosts: [],
  bootstrap_run_id: `run-${id}`,
});

/** Mock both lists the Installs tab reads: the install operations and the runs they created. */
const mockInstalls = (ids: Array<[string, string]>) => {
  useOmOperations.mockReturnValue({
    data: ids.map(([id, at]) => installOp(id, at)),
    isLoading: false,
    error: null,
  });
  useOmBootstrapRuns.mockReturnValue({
    data: ids.map(([id, at]) => run(id, at)),
    isLoading: false,
    error: null,
  });
};

const hover = (iso: string) =>
  `${new Date(iso).toLocaleString()} (${browserTimezone()})`;

describe('AutomationsPage installs', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date(NOW));
    mockInstalls([
      ['recent', RECENT],
      ['old', OLD],
    ]);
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

describe('AutomationsPage header', () => {
  const NodesProbe = () => {
    const { pathname, search } = useLocation();
    return <output data-testid="location">{`${pathname}${search}`}</output>;
  };

  beforeEach(() => {
    mockInstalls([['recent', RECENT]]);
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
    mockInstalls([]);
    render(
      <MemoryRouter initialEntries={['/operations/automations']}>
        <AutomationsPage />
      </MemoryRouter>
    );

    expect(screen.getByText(/come back to what it did\.$/)).toBeInTheDocument();
    expect(screen.queryByText(/Start one from a node/)).toBeNull();
  });
});
