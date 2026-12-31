import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { searchInvestigations } from 'api/assistant';
import type { Investigation } from 'types/assistant.types';
import { LocationProbe, wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { INVESTIGATION } from 'webmcp/assistant/investigations/testInvestigation';
import { InvestigationsPage } from './InvestigationsPage';

vi.mock('api/assistant');

const search = vi.mocked(searchInvestigations);
const lastSearch = () => search.mock.lastCall?.[0];

const OTHER: Investigation = {
  ...INVESTIGATION,
  investigationId: 'i2',
  title: '<b>Disk full</b>',
  status: 'resolved',
  serviceNames: ['pg1', 'pg2'],
  ticketId: 'INC0010023',
  ticketUrl: 'https://tickets.example.com/1',
  author: 'viewer1',
  isAuthor: false,
  shared: true,
};

const renderPage = (query = '') =>
  render(
    <TestWrapper
      routerProps={{ initialEntries: [`/assistant/investigations${query}`] }}
    >
      {wrapWithQueryProvider(<InvestigationsPage />)}
      <LocationProbe />
    </TestWrapper>
  );

const rowOf = async (title: string) => {
  const row = (await screen.findByRole('link', { name: title })).closest('tr');
  return within(row as HTMLElement);
};

beforeEach(() => {
  localStorage.clear();
  search.mockReset().mockResolvedValue({
    investigations: [INVESTIGATION, OTHER],
    totalItems: 60,
  });
});

describe('InvestigationsPage', () => {
  it('lists the investigations that PMM Server gives', async () => {
    renderPage();

    const own = await rowOf('Slow orders on db1');
    expect(own.getByText('Open')).toBeInTheDocument();
    expect(own.getByText('db1')).toBeInTheDocument();
    expect(own.getByText('admin (you)')).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Slow orders on db1' })
    ).toHaveAttribute('href', '/assistant/investigations/i1');

    const other = await rowOf('<b>Disk full</b>');
    expect(other.getByText('Resolved')).toBeInTheDocument();
    expect(other.getByText('pg2')).toBeInTheDocument();
    expect(other.getByRole('link', { name: 'INC0010023' })).toHaveAttribute(
      'href',
      'https://tickets.example.com/1'
    );
    expect(other.getByText('viewer1')).toBeInTheDocument();
    expect(lastSearch()).toEqual({ pageIndex: 0, pageSize: 25 });
  });

  it('takes the search, the filters and the page from the address', async () => {
    renderPage(
      '?q=orders&f.status=resolved&f.author=shared&page=2&pageSize=10'
    );

    await rowOf('Slow orders on db1');
    expect(lastSearch()).toEqual({
      search: 'orders',
      status: 'resolved',
      scope: 'shared',
      pageIndex: 1,
      pageSize: 10,
    });
  });

  it('ignores filters that it does not know', async () => {
    renderPage('?f.status=closed&f.author=everybody');

    await rowOf('Slow orders on db1');
    expect(lastSearch()).toEqual({ pageIndex: 0, pageSize: 25 });
  });

  it('asks PMM Server for another filter, from the first page', async () => {
    renderPage('?page=2');
    await rowOf('Slow orders on db1');
    expect(lastSearch()).toMatchObject({ pageIndex: 1 });

    const status = screen.getByRole('combobox', { name: /Status/ });
    fireEvent.mouseDown(status);
    fireEvent.click(await screen.findByRole('option', { name: /Resolved/ }));

    await waitFor(() =>
      expect(lastSearch()).toEqual({
        status: 'resolved',
        pageIndex: 0,
        pageSize: 25,
      })
    );
    await waitFor(() =>
      expect(screen.getByTestId('location-probe')).toHaveTextContent(
        /^\/assistant\/investigations\?f\.status=resolved$/
      )
    );
  });

  it('tells nothing saved from nothing found', async () => {
    search.mockResolvedValue({ investigations: [], totalItems: 0 });
    const { unmount } = renderPage();
    expect(
      await screen.findByText('No saved investigations yet')
    ).toBeInTheDocument();
    unmount();

    renderPage('?q=orders');
    expect(
      await screen.findByText('No investigation matches the search and filters')
    ).toBeInTheDocument();
  });

  it('says when they can not be loaded, and tries again', async () => {
    search.mockRejectedValueOnce(new Error('failed'));
    renderPage();

    expect(
      await screen.findByText('PMM could not load the investigations.')
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

    await rowOf('Slow orders on db1');
  });
});
