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
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { beforeEach, describe, expect, it } from 'vitest';
import { NotFoundPage } from '../src/NotFoundPage';

const Messages = {
  title: 'Page not found',
  description:
    'The link or bookmark you used may be out of date. Use the sidebar to find what you need.',
};

const renderAt = (initialEntries: string[]) =>
  render(
    <MemoryRouter initialEntries={initialEntries}>
      <Routes>
        <Route path="/operations/fleet" element={<div>Fleet page</div>} />
        <Route path="/operations/nodes" element={<div>Nodes page</div>} />
        <Route path="*" element={<NotFoundPage />} />
      </Routes>
    </MemoryRouter>
  );

describe('NotFoundPage', () => {
  beforeEach(() => {
    window.history.replaceState(null, '');
  });

  it('shows the heading and explanation', () => {
    renderAt(['/operations/no-such-page']);

    expect(
      screen.getByRole('heading', { level: 1, name: Messages.title })
    ).toBeInTheDocument();
    expect(screen.getAllByText(Messages.title)).toHaveLength(1);
    expect(screen.getByText(Messages.description)).toBeInTheDocument();
  });

  it('links to PMM Home', () => {
    renderAt(['/operations/no-such-page']);

    expect(
      screen.getByRole('link', { name: 'Go to Home page' })
    ).toHaveAttribute('href', '/graph/d/pmm-home');
  });

  it('hides "Go back" when the user landed here directly', () => {
    window.history.replaceState({ idx: 0 }, '');
    renderAt(['/operations/no-such-page']);

    expect(screen.queryByRole('button', { name: 'Go back' })).toBeNull();
  });

  it('hides "Go back" when there is no history state', () => {
    window.history.replaceState(null, '');
    renderAt(['/operations/no-such-page']);

    expect(screen.queryByRole('button', { name: 'Go back' })).toBeNull();
  });

  it('hides "Go back" at idx 0 even with earlier router entries', () => {
    window.history.replaceState({ idx: 0 }, '');
    renderAt(['/operations/nodes', '/operations/no-such-page']);

    expect(screen.queryByRole('button', { name: 'Go back' })).toBeNull();
  });

  it('shows "Go back" and returns to the previous page when there is history', () => {
    window.history.replaceState({ idx: 2 }, '');
    renderAt([
      '/operations/nodes',
      '/operations/fleet',
      '/operations/no-such-page',
    ]);

    fireEvent.click(screen.getByRole('button', { name: 'Go back' }));

    expect(screen.getByText('Fleet page')).toBeInTheDocument();
    expect(screen.queryByTestId('not-found-page')).toBeNull();
  });
});
