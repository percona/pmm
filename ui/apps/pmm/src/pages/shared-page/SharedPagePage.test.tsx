import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react';
import { createPage, deleteShare, getShare } from 'api/assistant';
import { queryInstant, queryRange } from 'api/metrics';
import { getProblems } from 'api/problems';
import { SnackbarProvider } from 'notistack';
import { Route, Routes } from 'react-router-dom';
import type { PageShare } from 'types/assistant.types';
import { TEST_USER_VIEWER } from 'utils/testStubs';
import {
  LocationProbe,
  wrapWithQueryProvider,
  wrapWithSettings,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, expect, it, vi } from 'vitest';
import { CONTENT, failure, PAGE } from 'webmcp/assistant/pages/testPage';
import { SharedPagePage } from './SharedPagePage';

vi.mock('api/assistant');
vi.mock('api/metrics');
vi.mock('api/problems');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => false,
}));

const CREATED_AT = '2026-12-01T12:00:00Z';
const share = (changes: Partial<PageShare> = {}): PageShare => ({
  shareId: 's1',
  title: 'Overview',
  content: PAGE.content,
  textsHidden: false,
  author: 'dba',
  isAuthor: false,
  canDelete: false,
  createdAt: CREATED_AT,
  ...changes,
});

const renderPage = (changes?: Partial<PageShare>) => {
  if (changes) {
    vi.mocked(getShare).mockResolvedValue(share(changes));
  }
  render(
    <TestWrapper
      routerProps={{ initialEntries: ['/assistant/shared/s1'] }}
      userContext={{
        isLoading: false,
        user: {
          ...TEST_USER_VIEWER,
          preferences: { ...TEST_USER_VIEWER.preferences, timezone: 'UTC' },
        },
      }}
    >
      <SnackbarProvider />
      {wrapWithQueryProvider(
        wrapWithSettings(
          <Routes>
            <Route path="/assistant/shared/:id" element={<SharedPagePage />} />
            <Route path="*" element={<div>Another page</div>} />
          </Routes>,
          { frontend: { datasources: { Metrics: { uid: 'uid1' } } } }
        )
      )}
      <LocationProbe />
    </TestWrapper>
  );
};

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(getShare).mockResolvedValue(share());
  vi.mocked(queryRange).mockResolvedValue([]);
  vi.mocked(queryInstant).mockResolvedValue([{ labels: {}, value: 42 }]);
});

it('shows a Viewer the page over its fixed period, with the assistant off', async () => {
  renderPage();

  expect(
    await screen.findByRole('heading', { name: 'Overview' })
  ).toBeInTheDocument();
  expect(
    screen.getByText(/^Shared by dba, Dec 1, 12:00\./)
  ).toBeInTheDocument();
  expect(screen.getByText('db1 is slow.')).toBeInTheDocument();
  await waitFor(() => expect(screen.getAllByText('42')).toHaveLength(2));
  expect(screen.getByRole('group', { name: 'Uptime' })).toHaveTextContent(
    'Dec 1, 11:00'
  );
  // The query ends when the link was made.
  expect(vi.mocked(queryInstant).mock.calls[0][2]).toBe(
    Date.parse(CREATED_AT) / 1000
  );
  for (const name of [/^Pin/, /^Actions for/, 'Delete link']) {
    expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
  }
});

it('says that texts were left out, and that blocks have no data for this reader', async () => {
  vi.mocked(queryInstant).mockImplementation(async (_, expr) =>
    expr.includes('threads') ? [] : [{ labels: {}, value: 42 }]
  );
  renderPage({
    textsHidden: true,
    content: JSON.stringify({ ...CONTENT, blocks: CONTENT.blocks.slice(1) }),
  });

  expect(
    await screen.findByText(/^The texts of this page are left out/)
  ).toBeInTheDocument();
  expect(
    await screen.findByText('Some blocks have no data that you may read.')
  ).toBeInTheDocument();
});

it('says that problems are those of now, and offers no question', async () => {
  vi.mocked(getProblems).mockResolvedValue({
    problems: [{ severity: 'warning', source: 'alert', what: 'db1 is slow' }],
    total: 1,
    skipped: [],
  });
  renderPage({
    content: JSON.stringify({
      range: '1h',
      blocks: [{ id: 'b1', type: 'problems', title: 'Needs attention' }],
    }),
  });

  expect(await screen.findByText('db1 is slow')).toBeInTheDocument();
  expect(
    screen.getByRole('group', { name: 'Needs attention' })
  ).toHaveTextContent('Always shows what needs attention now.');
  expect(
    screen.queryByRole('button', { name: /^Investigate/ })
  ).not.toBeInTheDocument();
});

it('copies the page as Markdown, with the data that shows', async () => {
  vi.mocked(queryInstant).mockImplementation(async (_, expr) =>
    expr.includes('threads') ? [] : [{ labels: {}, value: 42 }]
  );
  renderPage();

  const copy = await screen.findByRole('button', { name: 'Copy as Markdown' });
  await waitFor(() => expect(copy).toBeEnabled());
  fireEvent.click(copy);

  expect(await screen.findByText('Copied')).toBeInTheDocument();
  expect(vi.mocked(navigator.clipboard.writeText)).toHaveBeenCalledWith(
    `# Overview

- Last hour, until 2026-12-01T12:00:00Z
- Shared by dba

db1 is slow.

(Written 2026-12-30T12:00:00Z)

- **Uptime** (2026-12-01T11:00:00.000Z to 2026-12-01T12:00:00.000Z)
  - Value at the end: 42

- **Threads**: No data in this period.
`
  );
});

it('prints the title, the fixed period and who printed it', async () => {
  renderPage();
  await screen.findByText('db1 is slow.');

  act(() => void window.dispatchEvent(new Event('beforeprint')));

  expect(
    screen.getByText('Last hour, until Dec 1, 2026, 12:00 (UTC)')
  ).toBeInTheDocument();
  expect(screen.getByText(/^Printed by viewer, /)).toBeInTheDocument();
});

it.each([
  ['names the link that its texts come from', false, 's1'],
  ['names no link without the texts', true, undefined],
])('saves a copy, opens it, and %s', async (_, textsHidden, shareId) => {
  vi.mocked(createPage).mockResolvedValue({ ...PAGE, pageId: 'p2' });
  renderPage({ textsHidden });

  fireEvent.click(await screen.findByRole('button', { name: 'Save a copy' }));

  await waitFor(() =>
    expect(screen.getByTestId('location-probe')).toHaveTextContent(
      '/assistant/pages/p2'
    )
  );
  expect(vi.mocked(createPage).mock.calls[0][0]).toEqual({
    title: 'Overview',
    content: PAGE.content,
    shareId,
  });
});

it('deletes the link for those who may', async () => {
  renderPage({ canDelete: true });

  fireEvent.click(await screen.findByRole('button', { name: 'Delete link' }));
  fireEvent.click(await screen.findByTestId('delete-page-link-confirm'));

  await waitFor(() =>
    expect(screen.getByTestId('location-probe')).toHaveTextContent('/home')
  );
  expect(vi.mocked(deleteShare).mock.calls[0][0]).toBe('s1');
});

it('says that a link does not work any more', async () => {
  vi.mocked(getShare).mockRejectedValue(failure(404));
  renderPage();

  expect(await screen.findByText('Page not found')).toBeInTheDocument();
  expect(screen.getByText('Its link was deleted.')).toBeInTheDocument();
});
