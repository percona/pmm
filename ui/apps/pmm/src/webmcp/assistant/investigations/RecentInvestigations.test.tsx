import { fireEvent, render, screen } from '@testing-library/react';
import { searchInvestigations } from 'api/assistant';
import { MemoryRouter } from 'react-router-dom';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { beforeEach, expect, it, vi } from 'vitest';
import { RecentInvestigations } from './RecentInvestigations';
import { INVESTIGATION } from './testInvestigation';

vi.mock('api/assistant');

const search = vi.mocked(searchInvestigations);

const renderSection = () =>
  render(
    <MemoryRouter>
      {wrapWithQueryProvider(<RecentInvestigations max={5} />)}
    </MemoryRouter>
  );

beforeEach(() => {
  search
    .mockReset()
    .mockResolvedValue({ investigations: [INVESTIGATION], totalItems: 8 });
});

it('links to the last investigations and to all of them', async () => {
  renderSection();

  const link = await screen.findByRole('link', { name: /^Slow orders on db1/ });
  expect(link).toHaveAttribute('href', '/assistant/investigations/i1');
  expect(link).toHaveTextContent('Open · db1 · admin');
  expect(screen.getByRole('link', { name: 'Show all' })).toHaveAttribute(
    'href',
    '/assistant/investigations'
  );
  expect(search.mock.calls[0][0]).toEqual({ pageSize: 5 });
});

it('says how to save the first one', async () => {
  search.mockResolvedValue({ investigations: [], totalItems: 0 });
  renderSection();

  expect(
    await screen.findByText(/choose "Save as investigation"/)
  ).toBeInTheDocument();
});

it('says when they can not be loaded, and tries again', async () => {
  search.mockRejectedValueOnce(new Error('failed'));
  renderSection();

  fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));

  expect(
    await screen.findByRole('link', { name: /^Slow orders/ })
  ).toBeInTheDocument();
});
