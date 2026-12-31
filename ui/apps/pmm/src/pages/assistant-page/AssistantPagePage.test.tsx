import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import {
  createShare,
  deletePage,
  deletePin,
  deleteShare,
  getAssistantSettings,
  getPage,
  listShares,
  pinPage,
  updatePage,
} from 'api/assistant';
import { queryInstant, queryRange } from 'api/metrics';
import { SnackbarProvider } from 'notistack';
import { Link, Route, Routes } from 'react-router-dom';
import type { AssistantSettings, PageShare } from 'types/assistant.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import {
  LocationProbe,
  wrapWithQueryProvider,
  wrapWithSettings,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  AssistantProvider,
  useAssistant,
} from 'webmcp/assistant/assistantContext';
import type { PageContent } from 'webmcp/assistant/pages/pageContent';
import {
  CONTENT,
  failure,
  PAGE,
  pageWith,
} from 'webmcp/assistant/pages/testPage';
import { AssistantPagePage } from './AssistantPagePage';

const assistant = vi.hoisted(() => ({ available: true }));
vi.mock('api/assistant');
vi.mock('api/metrics');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));

const get = vi.mocked(getPage);
const update = vi.mocked(updatePage);

const SHARE: PageShare = {
  shareId: 's1',
  title: PAGE.title,
  content: '',
  textsHidden: false,
  author: 'admin',
  isAuthor: true,
  canDelete: true,
  createdAt: '2026-12-30T12:00:00Z',
};

const Panel = () => {
  const { open } = useAssistant();
  return <output data-testid="panel">{open ? 'open' : 'closed'}</output>;
};

const renderPage = (path = '/assistant/pages/p1') =>
  render(
    <TestWrapper
      routerProps={{ initialEntries: [path] }}
      userContext={{
        isLoading: false,
        user: {
          ...TEST_USER_ADMIN,
          preferences: { ...TEST_USER_ADMIN.preferences, timezone: 'UTC' },
        },
      }}
    >
      <SnackbarProvider />
      {wrapWithQueryProvider(
        wrapWithSettings(
          <AssistantProvider>
            <Routes>
              <Route
                path="/assistant/pages/:id"
                element={<AssistantPagePage />}
              />
              <Route
                path="*"
                element={<Link to="/assistant/pages/p1">Another page</Link>}
              />
            </Routes>
            <Panel />
          </AssistantProvider>,
          { frontend: { datasources: { Metrics: { uid: 'uid1' } } } }
        )
      )}
      <LocationProbe />
    </TestWrapper>
  );

const button = (name: string) => screen.getByRole('button', { name });
const press = (name: string) => fireEvent.click(button(name));
const choose = async (name: string) =>
  fireEvent.click(await screen.findByRole('menuitem', { name }));
const inMenuOf = async (block: string, item: string) => {
  fireEvent.click(
    await screen.findByRole('button', { name: `Actions for ${block}` })
  );
  await choose(item);
};
const saved = () =>
  JSON.parse(update.mock.lastCall?.[0].content ?? '') as PageContent;
const ids = ({ blocks }: PageContent) => blocks.map(({ id }) => id);
const names = () =>
  within(screen.getByRole('list', { name: 'Blocks of the page' }))
    .getAllByRole('button', { name: /^Actions for / })
    .map((action) => action.getAttribute('aria-label')?.slice(12));

beforeEach(() => {
  vi.resetAllMocks();
  assistant.available = true;
  get.mockResolvedValue(PAGE);
  vi.mocked(listShares).mockResolvedValue([]);
  vi.mocked(queryRange).mockResolvedValue([]);
  vi.mocked(queryInstant).mockImplementation(async (_, expr) =>
    expr.includes('threads') ? [] : [{ labels: {}, value: 42 }]
  );
  update.mockImplementation(async ({ title, content, revision }) => {
    const page = {
      ...PAGE,
      title: title ?? PAGE.title,
      content: content ?? PAGE.content,
      revision: revision + 1,
    };
    get.mockResolvedValue(page);
    return page;
  });
});

describe('what the page shows', () => {
  it('has the texts with their time, and the blocks with the data of now', async () => {
    renderPage();

    expect(
      await screen.findByRole('heading', { name: 'Overview' })
    ).toBeInTheDocument();
    expect(screen.getByText('db1 is slow.')).toBeInTheDocument();
    expect(screen.getByText(/^Written /)).toHaveTextContent('12:00');
    const uptime = screen.getByRole('group', { name: 'Uptime' });
    await waitFor(() => expect(uptime).toHaveTextContent('42'));
    expect(uptime).toHaveTextContent('Last 1 hour');
    expect(await screen.findByText('No data in this period.')).toBeVisible();
  });

  it('starts at the top when a link opens it, not when it loads', async () => {
    const scrollTo = vi.spyOn(window, 'scrollTo').mockReturnValue();
    const { unmount } = renderPage();
    await screen.findByText('db1 is slow.');
    expect(scrollTo).not.toHaveBeenCalled();
    unmount();

    renderPage('/other');
    fireEvent.click(screen.getByRole('link', { name: 'Another page' }));
    await screen.findByText('db1 is slow.');
    expect(scrollTo).toHaveBeenCalledExactlyOnceWith(0, 0);
  });

  it('says why a block failed, and keeps the others', async () => {
    vi.mocked(queryInstant).mockImplementation(async (_, expr) => {
      if (expr.includes('threads')) {
        throw failure(422, 'bad query');
      }
      return [{ labels: {}, value: 42 }];
    });
    renderPage();

    expect(
      await screen.findByText(/^PMM could not load this: .*bad query/)
    ).toBeInTheDocument();
    expect(await screen.findByText('42')).toBeInTheDocument();
  });

  it('says so on blocks that do not follow the page', async () => {
    const stat = { type: 'stat', query: 'up' };
    get.mockResolvedValue(
      pageWith({
        blocks: [
          { ...stat, id: 'a', title: 'Own', period_from: 'now-6h' },
          {
            ...stat,
            id: 'b',
            title: 'Past',
            period_from: '2026-12-01T00:00:00Z',
            period_to: '2026-12-02T00:00:00Z',
          },
        ],
      })
    );
    renderPage();

    expect(await screen.findByRole('group', { name: 'Own' })).toHaveTextContent(
      "Its own period: it does not follow the page's."
    );
    expect(screen.getByRole('group', { name: 'Past' })).toHaveTextContent(
      'Fixed period: it does not move with time.'
    );
  });

  it('reads the data again on demand', async () => {
    renderPage();
    await screen.findByText('42');
    vi.mocked(queryInstant).mockResolvedValue([{ labels: {}, value: 43 }]);

    press('Refresh');

    expect((await screen.findAllByText('43')).length).toBeGreaterThan(0);
  });

  it('says that a page does not exist', async () => {
    get.mockRejectedValue(failure(404));
    renderPage();

    expect(await screen.findByText('Page not found')).toBeInTheDocument();
  });

  it('tries again when the page can not be read', async () => {
    get.mockRejectedValueOnce(failure(500));
    renderPage();

    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));

    expect(await screen.findByText('db1 is slow.')).toBeInTheDocument();
  });

  it('can still delete a page of another version of PMM', async () => {
    get.mockResolvedValue({ ...PAGE, content: '{"range":"1y"}' });
    renderPage();

    expect(
      await screen.findByText(/^This page comes from another version of PMM/)
    ).toBeInTheDocument();
    press('More actions');
    await choose('Delete');
    fireEvent.click(await screen.findByTestId('delete-page-confirm'));

    await waitFor(() => expect(deletePage).toHaveBeenCalled());
    expect(vi.mocked(deletePage).mock.calls[0][0]).toBe('p1');
  });
});

describe('export', () => {
  const ticketUrlTemplate =
    'https://jira.example.com/create?summary={title}&description={text}&url={link}';

  beforeEach(() => {
    vi.mocked(getAssistantSettings).mockResolvedValue({
      ticketUrlTemplate,
    } as AssistantSettings);
  });

  it('waits for the data, then copies it as Markdown', async () => {
    let answer = () => {};
    vi.mocked(queryInstant).mockReturnValue(
      new Promise((resolve) => {
        answer = () => resolve([{ labels: {}, value: 42 }]);
      })
    );
    renderPage();
    await screen.findByText('db1 is slow.');
    press('More actions');
    const copy = await screen.findByRole('menuitem', {
      name: 'Copy as Markdown',
    });
    expect(copy).toHaveAttribute('aria-disabled', 'true');

    answer();
    await waitFor(() => expect(copy).not.toHaveAttribute('aria-disabled'));
    fireEvent.click(copy);

    expect(await screen.findByText('Copied')).toBeInTheDocument();
    const [markdown] = vi.mocked(navigator.clipboard.writeText).mock
      .lastCall as [string];
    expect(markdown).toMatch(
      /^# Overview\n\n- Last hour\n\ndb1 is slow\.\n[^]*- \*\*Uptime\*\*[^]*Value at the end: 42/
    );
  });

  it('prints the title and the range', async () => {
    const print = vi.spyOn(window, 'print').mockReturnValue();
    renderPage();
    await screen.findAllByText('42');
    press('More actions');
    await choose('Print or save as PDF');

    expect(screen.getByText('Last hour')).toBeInTheDocument();
    expect(screen.getByText(/^Printed by admin, /)).toBeInTheDocument();
    await waitFor(() => expect(print).toHaveBeenCalledOnce());
  });

  it('fills in a ticket, and says that its link is private', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    renderPage();
    await screen.findAllByText('42');
    press('More actions');
    fireEvent.click(
      await screen.findByRole('menuitem', {
        name: /^Create ticket\s*Only you can open the link in it\./,
      })
    );

    const { searchParams } = new URL(String(open.mock.calls[0][0]));
    expect(searchParams.get('summary')).toBe('Overview');
    expect(searchParams.get('description')).toContain('Value at the end: 42');
  });

  it('is not there for a page of another version of PMM', async () => {
    get.mockResolvedValue({ ...PAGE, content: '{}' });
    renderPage();
    await screen.findByText(/^This page comes from another version of PMM/);
    press('More actions');

    expect(
      await screen.findByRole('menuitem', { name: 'Rename' })
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('menuitem', { name: 'Copy as Markdown' })
    ).not.toBeInTheDocument();
  });
});

describe('changes by hand', () => {
  it('moves a block, saves at once, and keeps the focus on its menu', async () => {
    renderPage();
    await inMenuOf('db1 is slow.', 'Move down');

    await waitFor(() => expect(update).toHaveBeenCalled());
    expect(update.mock.lastCall?.[0]).toMatchObject({
      pageId: 'p1',
      revision: 3,
    });
    expect(ids(saved())).toEqual(['b2', 'b1', 'b3']);
    await waitFor(() =>
      expect(names()).toEqual(['Uptime', 'db1 is slow.', 'Threads'])
    );
    await waitFor(() =>
      expect(button('Actions for db1 is slow.')).toHaveFocus()
    );
  });

  it('removes a block, and moves the focus to the next one', async () => {
    renderPage();
    await inMenuOf('Uptime', 'Remove');

    await waitFor(() => expect(names()).toEqual(['db1 is slow.', 'Threads']));
    await waitFor(() => expect(button('Actions for Threads')).toHaveFocus());
  });

  it('keeps the focus on the page after its last block is gone', async () => {
    get.mockResolvedValue(pageWith({ blocks: [CONTENT.blocks[1]] }));
    renderPage();
    await inMenuOf('Uptime', 'Remove');

    expect(await screen.findByText('Nothing on this page')).toBeInTheDocument();
    await waitFor(() =>
      expect(
        screen.getByRole('list', { name: 'Blocks of the page' })
      ).toHaveFocus()
    );
  });

  it('takes a change back', async () => {
    renderPage();
    await inMenuOf('Uptime', 'Remove');

    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }));

    await waitFor(() =>
      expect(names()).toEqual(['db1 is slow.', 'Uptime', 'Threads'])
    );
    expect(update.mock.lastCall?.[0]).toMatchObject({
      revision: 4,
      content: PAGE.content,
    });
  });

  it('changes the width, and the menu offers the other one', async () => {
    renderPage();
    await inMenuOf('Uptime', 'Full width');

    await waitFor(() => expect(update).toHaveBeenCalled());
    expect(saved().blocks[1]).not.toHaveProperty('width');
    fireEvent.click(button('Actions for Uptime'));
    expect(
      await screen.findByRole('menuitem', { name: 'Half width' })
    ).toBeInTheDocument();
  });

  it('changes a text, and dates it anew', async () => {
    renderPage();
    await inMenuOf('db1 is slow.', 'Edit text');
    fireEvent.change(
      await screen.findByRole('textbox', { name: 'Text, in Markdown' }),
      { target: { value: 'db1 is **fine**.' } }
    );
    press('Save');

    expect(await screen.findByText('fine')).toBeInTheDocument();
    const [text] = saved().blocks;
    expect(text).toMatchObject({ id: 'b1', text: 'db1 is **fine**.' });
    expect(text.written_at).not.toBe(CONTENT.blocks[0].written_at);
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    );
  });

  it.each([
    ['changed', [{ ...CONTENT.blocks[0], text: 'db1 is down.' }]],
    ['removed', []],
  ])(
    'keeps what the user typed when the text was %s in the meantime',
    async (_, blocks) => {
      renderPage();
      await inMenuOf('db1 is slow.', 'Edit text');
      const box = await screen.findByRole('textbox');
      fireEvent.change(box, { target: { value: 'Mine.' } });
      get.mockResolvedValue({
        ...pageWith({ blocks: [...blocks, ...CONTENT.blocks.slice(1)] }),
        revision: 4,
      });
      update.mockRejectedValueOnce(failure(409));
      press('Save');
      await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(button('Save')).toBeEnabled());
      press('Save');

      expect(
        await screen.findByText(/^This text changed or was removed/)
      ).toBeInTheDocument();
      expect(box).toHaveValue('Mine.');
      expect(update).toHaveBeenCalledOnce();
    }
  );

  it('changes the range of the data', async () => {
    renderPage();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Last 6 hours' })
    );

    await waitFor(() => expect(update).toHaveBeenCalled());
    expect(saved()).toEqual({ ...CONTENT, range: '6h' });
    expect(screen.getByRole('group', { name: 'Time range' })).toHaveAttribute(
      'aria-disabled',
      'false'
    );
    await waitFor(() =>
      expect(screen.getByRole('group', { name: 'Uptime' })).toHaveTextContent(
        'Last 6 hours'
      )
    );
  });

  it('renames the page', async () => {
    renderPage();
    await screen.findByText('db1 is slow.');
    press('More actions');
    await choose('Rename');
    fireEvent.change(await screen.findByRole('textbox', { name: 'Name' }), {
      target: { value: 'Better' },
    });
    press('Save');

    expect(
      await screen.findByRole('heading', { name: 'Better' })
    ).toBeInTheDocument();
    expect(update.mock.lastCall?.[0]).toMatchObject({ title: 'Better' });
    expect(update.mock.lastCall?.[0].content).toBeUndefined();
  });

  it('shows the page as it is now when it changed in the meantime', async () => {
    renderPage();
    await screen.findByText('db1 is slow.');
    update.mockRejectedValue(failure(409));
    get.mockResolvedValue({
      ...pageWith({ blocks: CONTENT.blocks.slice(1) }),
      revision: 4,
    });

    await inMenuOf('Uptime', 'Remove');

    expect(
      await screen.findByText(/^This page changed in the meantime\./)
    ).toBeInTheDocument();
    expect(names()).toEqual(['Uptime', 'Threads']);
  });

  it('says why PMM refused a change', async () => {
    update.mockRejectedValue(failure(400, 'The page is too large.'));
    renderPage();
    await inMenuOf('Uptime', 'Remove');

    expect(
      await screen.findByText(
        'PMM could not save the page: The page is too large.'
      )
    ).toBeInTheDocument();
    expect(names()).toEqual(['db1 is slow.', 'Uptime', 'Threads']);
  });
});

describe('actions', () => {
  it('opens the panel for a change, unless the assistant is off', async () => {
    const { unmount } = renderPage();
    fireEvent.click(
      await screen.findByRole('button', { name: 'Ask for a change' })
    );
    expect(screen.getByTestId('panel')).toHaveTextContent('open');
    expect(
      screen.queryByRole('button', { name: 'Ask for a change' })
    ).not.toBeInTheDocument();
    unmount();

    assistant.available = false;
    renderPage();
    await screen.findByText('db1 is slow.');
    expect(
      screen.queryByRole('button', { name: 'Ask for a change' })
    ).not.toBeInTheDocument();
  });

  it('pins and unpins the page', async () => {
    renderPage();
    get.mockResolvedValue({ ...PAGE, pinId: 'pin1' });
    fireEvent.click(await screen.findByRole('button', { name: 'Pin to Home' }));

    fireEvent.click(await screen.findByRole('button', { name: 'Unpin' }));
    expect(vi.mocked(pinPage).mock.calls[0][0]).toBe('p1');

    await waitFor(() => expect(deletePin).toHaveBeenCalled());
    expect(vi.mocked(deletePin).mock.calls[0][0]).toBe('pin1');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it('says that the links stop working before it deletes the page', async () => {
    renderPage();
    await screen.findByText('db1 is slow.');
    press('More actions');
    await choose('Delete');
    expect(await screen.findByRole('dialog')).toHaveTextContent(
      'Delete "Overview"? Its links stop working.'
    );

    fireEvent.click(screen.getByTestId('delete-page-confirm'));

    await waitFor(() =>
      expect(screen.getByTestId('location-probe')).toHaveTextContent(
        /^\/assistant$/
      )
    );
  });
});

describe('Share', () => {
  const openShare = async () => {
    renderPage();
    fireEvent.click(await screen.findByRole('button', { name: 'Share' }));
    return screen.findByRole('dialog');
  };

  it('says who reads what, and makes a link only on demand', async () => {
    const dialog = await openShare();
    expect(dialog).toHaveTextContent(
      'The texts show only to people who may read at least as much as you.'
    );
    expect(createShare).not.toHaveBeenCalled();

    vi.mocked(createShare).mockResolvedValue(SHARE);
    vi.mocked(listShares).mockResolvedValue([SHARE]);
    press('Make a link');

    expect(
      await within(dialog).findByText(/\/pmm-ui\/assistant\/shared\/s1$/)
    ).toBeInTheDocument();
    expect(vi.mocked(createShare).mock.calls[0][0]).toMatchObject({
      pageId: 'p1',
      revision: 3,
    });
  });

  it('reads the page again when a link could not be made of it', async () => {
    await openShare();
    vi.mocked(createShare).mockRejectedValue(failure(409));
    const reads = get.mock.calls.length;
    press('Make a link');

    await waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(reads));
  });

  it('says that readers never get texts that PMM can not check', async () => {
    get.mockResolvedValue({ ...PAGE, textsShareable: false });

    const dialog = await openShare();

    expect(dialog).toHaveTextContent(
      'The texts of this page do not show to anyone else'
    );
    expect(dialog).not.toHaveTextContent('at least as much as you');
  });

  it('deletes a link', async () => {
    vi.mocked(listShares).mockResolvedValue([SHARE]);
    await openShare();
    fireEvent.click(
      await screen.findByRole('button', { name: /^Delete the link made / })
    );
    const confirm = await screen.findByTestId('delete-page-link-confirm');

    vi.mocked(listShares).mockResolvedValue([]);
    fireEvent.click(confirm);

    await waitFor(() =>
      expect(vi.mocked(deleteShare).mock.calls[0]?.[0]).toBe('s1')
    );
    await waitFor(() =>
      expect(
        screen.queryByRole('list', { name: 'Links of this page' })
      ).not.toBeInTheDocument()
    );
  });
});
