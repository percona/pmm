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
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import {
  OM_ROUTE_AUTOMATIONS,
  OM_ROUTE_INSTALL,
  OM_ROUTE_NODES,
  OM_ROUTE_SETTINGS,
} from '../src/constants';
import { OmApp } from '../src/OmApp';
import { asReadOnlyReader } from './auth';

vi.mock('../src/inventoryHooks', () => ({
  useOmInventoryRuns: () => ({ data: [] }),
}));
vi.mock('../src/BootstrapPage', () => ({
  BootstrapPage: () => <div data-testid="bootstrap-page" />,
}));
vi.mock('../src/FleetPage', () => ({
  FleetPage: () => <div data-testid="fleet-page" />,
}));
vi.mock('../src/NodesPage', () => ({
  NodesPage: () => <div data-testid="nodes-page" />,
}));
vi.mock('../src/AutomationsPage', () => ({
  AutomationsPage: () => <div data-testid="automations-page" />,
}));
vi.mock('../src/SettingsPage', () => ({
  SettingsPage: () => <div data-testid="settings-page" />,
}));

const MOUNT = '/operations';

const openInstall = () =>
  render(
    <MemoryRouter initialEntries={[`${MOUNT}/${OM_ROUTE_INSTALL}`]}>
      <Routes>
        <Route path={`${MOUNT}/*`} element={<OmApp />} />
      </Routes>
    </MemoryRouter>
  );

describe('OmApp', () => {
  it.each([
    ['Fleet', MOUNT, 'fleet-page'],
    ['Nodes', `${MOUNT}/${OM_ROUTE_NODES}`, 'nodes-page'],
    ['Automations', `${MOUNT}/${OM_ROUTE_AUTOMATIONS}`, 'automations-page'],
    ['Settings', `${MOUNT}/${OM_ROUTE_SETTINGS}`, 'settings-page'],
    ['legacy hosts (redirects to Nodes)', `${MOUNT}/hosts`, 'nodes-page'],
  ])('renders %s rather than the not-found page', (_, path, testId) => {
    render(
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path={`${MOUNT}/*`} element={<OmApp />} />
        </Routes>
      </MemoryRouter>
    );

    expect(screen.getByTestId(testId)).toBeInTheDocument();
    expect(screen.queryByTestId('not-found-page')).toBeNull();
  });

  it('answers an unknown address with the not-found page', () => {
    render(
      <MemoryRouter initialEntries={[`${MOUNT}/no-such-page`]}>
        <Routes>
          <Route path={`${MOUNT}/*`} element={<OmApp />} />
        </Routes>
      </MemoryRouter>
    );

    expect(screen.getByTestId('not-found-page')).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: /go to home page/i })
    ).toHaveAttribute('href', '/graph/d/pmm-home');
  });

  it('serves the install page to a reader who may act', () => {
    openInstall();

    expect(screen.getByTestId('bootstrap-page')).toBeInTheDocument();
  });

  it('answers a direct link to the install page with the Admin role it needs', () => {
    asReadOnlyReader();
    openInstall();

    expect(screen.queryByTestId('bootstrap-page')).toBeNull();
    expect(screen.getByTestId('read-only-notice')).toHaveTextContent(
      "You don't have permission to install MongoDB."
    );
  });
});
