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
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it } from 'vitest';
import { OmBreadcrumbProvider } from '../src/components/OmBreadcrumbs';
import { OmHeader } from '../src/components/OmHeader';

const links = () =>
  within(screen.getByTestId('om-breadcrumbs'))
    .getAllByRole('link')
    .map((link) => [
      link.getAttribute('aria-label') ?? link.textContent,
      link.getAttribute('href'),
    ]);

describe('OmHeader', () => {
  it('leads back through the host’s crumbs and Operations to the page', () => {
    render(
      <MemoryRouter initialEntries={['/operations/settings']}>
        <OmBreadcrumbProvider
          root={[
            { label: 'Home page', to: '/graph/', icon: <svg /> },
            { label: 'MongoDB', to: '/graph/d/mongo' },
          ]}
        >
          <OmHeader title="Settings" />
        </OmBreadcrumbProvider>
      </MemoryRouter>
    );

    const crumbs = within(screen.getByTestId('om-breadcrumbs'));
    expect(links()).toEqual([
      ['Home page', '/graph/'],
      ['MongoDB', '/graph/d/mongo'],
      ['Operations', '/operations'],
    ]);
    expect(crumbs.getByText('Settings')).toHaveAttribute(
      'aria-current',
      'page'
    );
    expect(
      screen.getByRole('heading', { level: 1, name: 'Settings' })
    ).toBeInTheDocument();
  });

  it('starts at Operations without a host to lead from', () => {
    render(
      <MemoryRouter initialEntries={['/operations/settings']}>
        <OmHeader title="Settings" />
      </MemoryRouter>
    );

    expect(links()).toEqual([['Operations', '/operations']]);
  });
});
