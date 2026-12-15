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
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { FleetPage } from '../src/FleetPage';
import { PmmTheme } from './testUtils';

vi.mock('../src/fleet-clusters-tab', () => ({
  FleetClustersSummary: ({ fallback }: { fallback: React.ReactNode }) =>
    fallback,
  FleetClustersTab: () => null,
}));
vi.mock('../src/FleetServicesTab', () => ({ FleetServicesTab: () => null }));
vi.mock('../src/components/SyncButton', () => ({ SyncButton: () => null }));
vi.mock('../src/projectHooks', () => ({
  useOmProjects: () => ({ data: [], isPending: false, isError: false }),
}));

describe('FleetPage', () => {
  it('darkens secondary text for reading on light cards', () => {
    render(
      <MemoryRouter>
        <FleetPage />
      </MemoryRouter>,
      { wrapper: PmmTheme }
    );

    expect(
      getComputedStyle(screen.getByText(/Every monitored MongoDB cluster/))
        .color
    ).toBe('rgba(40, 39, 39, 0.8)');
  });
});
