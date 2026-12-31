import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import {
  deleteInvestigation,
  getAssistantSettings,
  getInvestigation,
  listSimilarInvestigations,
  updateInvestigation,
} from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import { enqueueSnackbar } from 'notistack';
import { Route, Routes } from 'react-router-dom';
import type { AssistantSettings, Investigation } from 'types/assistant.types';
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
import { stat, topQueries } from 'webmcp/assistant/blocks/testSnapshots';
import { INVESTIGATION } from 'webmcp/assistant/investigations/testInvestigation';
import { InvestigationPage } from './InvestigationPage';

const assistant = vi.hoisted(() => ({ available: true }));
vi.mock('api/assistant');
vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));

const get = vi.mocked(getInvestigation);
const update = vi.mocked(updateInvestigation);
const similar = vi.mocked(listSimilarInvestigations);
const writeText = vi.fn();

const EVIDENCE = JSON.stringify([
  { type: 'block', snapshot: { ...topQueries, title: 'Top queries of db1' } },
  { type: 'block', snapshot: { ...stat, title: 'Uptime' } },
  {
    type: 'step',
    at: '2026-12-30T14:06:00Z',
    label: 'Looked up the schema of orders',
    state: 'done',
    input: '{"table":"orders"}',
    output: 'PRIMARY KEY (id)',
  },
  { type: 'unknown' },
]);

const answer = (
  investigation: Partial<Investigation> = {},
  evidence = EVIDENCE
) =>
  get.mockResolvedValue({
    investigation: { ...INVESTIGATION, ...investigation },
    evidence,
  });

const READER = {
  isAuthor: false,
  canDelete: false,
  author: 'viewer1',
  shared: true,
  conversationId: '',
};

const TICKET = {
  ticketId: 'INC0010023',
  ticketUrl: 'https://tickets.example.com/1',
};

const FOLLOWED = {
  timeline: [
    { time: '2026-12-30T13:00:42Z', text: 'The index was dropped.' },
    { time: '2026-12-30T13:20:00Z', text: '<b>It got slow.</b>' },
  ],
  confidence: 'medium' as const,
  confidenceReason: 'The plan *fits*.',
};

const failure = (status: number) =>
  new AxiosError('failed', undefined, undefined, undefined, {
    status,
  } as AxiosResponse);

const Panel = () => {
  const { open, question, chat } = useAssistant();
  return (
    <output data-testid="panel">
      {open ? (question?.prompt ?? chat.conversationId) : 'closed'}
    </output>
  );
};

const renderPage = async () => {
  render(
    <TestWrapper
      routerProps={{ initialEntries: ['/assistant/investigations/i1'] }}
      userContext={{
        isLoading: false,
        user: {
          ...TEST_USER_ADMIN,
          preferences: { ...TEST_USER_ADMIN.preferences, timezone: 'UTC' },
        },
      }}
    >
      {wrapWithQueryProvider(
        wrapWithSettings(
          <AssistantProvider>
            <Routes>
              <Route
                path="/assistant/investigations/:id"
                element={<InvestigationPage />}
              />
              <Route path="*" element={<div>Another page</div>} />
            </Routes>
            <Panel />
          </AssistantProvider>,
          { frontend: { datasources: { Metrics: { uid: 'uid1' } } } }
        )
      )}
      <LocationProbe />
    </TestWrapper>
  );
  await waitFor(() =>
    expect(
      screen.queryByRole('status', { name: 'Loading the investigation' })
    ).not.toBeInTheDocument()
  );
};

const button = (name: string) => screen.getByRole('button', { name });
const queryButton = (name: string) => screen.queryByRole('button', { name });

beforeEach(() => {
  window.sessionStorage.clear();
  assistant.available = true;
  get.mockReset();
  answer();
  update.mockReset().mockResolvedValue(INVESTIGATION);
  similar.mockReset().mockResolvedValue([]);
  vi.restoreAllMocks();
  vi.mocked(getAssistantSettings)
    .mockReset()
    .mockResolvedValue({
      ticketUrlTemplate: '',
    } as AssistantSettings);
  vi.mocked(deleteInvestigation).mockReset().mockResolvedValue(undefined);
  vi.mocked(enqueueSnackbar).mockReset();
  writeText.mockReset().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText },
    configurable: true,
  });
});

describe('InvestigationPage', () => {
  it('shows the texts, and the evidence as it was', async () => {
    await renderPage();

    expect(
      screen.getByRole('heading', { name: 'Slow orders on db1' })
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        /^Drafted with PMM Assistant, saved by admin · .*14:00, updated .*14:10$/
      )
    ).toBeInTheDocument();
    expect(screen.getByText('2.3 s').tagName).toBe('STRONG');
    expect(screen.getByText('orders.customer_id').tagName).toBe('CODE');
    expect(
      screen.getByText(/ALTER TABLE orders ADD INDEX/)
    ).toBeInTheDocument();

    const card = screen.getByRole('group', { name: 'Top queries of db1' });
    expect(card).toHaveTextContent(/Data as of .*14:05/);
    expect(
      within(card).getByRole('link', { name: 'Open in Query Analytics' })
    ).toBeInTheDocument();
    expect(
      screen.getByText('Looked up the schema of orders')
    ).toBeInTheDocument();
    expect(
      screen.getByText(/^1 item comes from another version of PMM/)
    ).toBeInTheDocument();
  });

  it('shows the timeline, and how sure the root cause is', async () => {
    answer(FOLLOWED);
    await renderPage();

    expect(
      screen
        .getAllByRole('heading', { level: 3 })
        .map(({ textContent }) => textContent)
    ).toEqual(['Summary', 'Timeline', 'Root cause', 'Fix', 'Evidence']);
    const [first, second] = within(
      screen.getByRole('list', { name: 'Timeline' })
    ).getAllByRole('listitem');
    expect(first).toHaveTextContent(
      'Dec 30, 2026, 13:00The index was dropped.'
    );
    expect(within(first).getByText('Dec 30, 2026, 13:00')).toHaveAttribute(
      'datetime',
      '2026-12-30T13:00:42Z'
    );
    expect(second).toHaveTextContent('<b>It got slow.</b>');
    expect(screen.getByText('Confidence: Medium')).toBeInTheDocument();
    expect(screen.getByText('The plan *fits*.')).toBeInTheDocument();
  });

  it('has nothing about a timeline or a confidence without them', async () => {
    await renderPage();

    expect(
      screen.queryByRole('heading', { name: 'Timeline' })
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/^Confidence/)).not.toBeInTheDocument();
  });

  it('links to similar ones, without a root cause that may not be read', async () => {
    const other = { ...INVESTIGATION, author: 'viewer1' };
    similar.mockResolvedValue([
      {
        ...other,
        investigationId: 'i2',
        title: 'Slow items',
        rootCause: 'No index on `items`. It was dropped.',
      },
      {
        ...other,
        investigationId: 'i3',
        title: 'Slow users',
        status: 'resolved',
        rootCause: 'Secret.',
        beyondAccess: true,
      },
    ]);
    await renderPage();

    const link = await screen.findByRole('link', { name: /^Slow items/ });
    expect(link).toHaveAttribute('href', '/assistant/investigations/i2');
    expect(link).toHaveTextContent(/Open · db1 · viewer1 · .*14:10/);
    expect(link).toHaveTextContent(/Root cause: No index on items\.$/);
    const hidden = screen.getByRole('link', { name: /^Slow users/ });
    expect(hidden).toHaveTextContent(/Resolved · /);
    expect(hidden).not.toHaveTextContent(/Root cause|Secret/);
    expect(similar).toHaveBeenCalledExactlyOnceWith(
      'i1',
      expect.any(AbortSignal)
    );
  });

  it.each([
    ['there are none', () => similar.mockResolvedValue([])],
    ['they can not be loaded', () => similar.mockRejectedValue(failure(500))],
  ])('has nothing about similar ones when %s', async (_name, set) => {
    set();
    await renderPage();

    await waitFor(() => expect(similar).toHaveBeenCalledOnce());
    expect(
      screen.queryByRole('heading', { name: 'Similar investigations' })
    ).not.toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(enqueueSnackbar).not.toHaveBeenCalled();
  });

  it('draws no HTML, images or links to other sites from the texts', async () => {
    answer({
      ...READER,
      title: '<img src=x>',
      summary:
        '<img src="https://evil.example/a"> ![b](https://evil.example/b) [c](https://evil.example/c) [d](javascript:alert(1))',
    });
    await renderPage();

    expect(
      screen.getByRole('heading', { name: '<img src=x>' })
    ).toBeInTheDocument();
    expect(
      document.querySelectorAll(
        'img, [src], a[href*="evil"], a[href^="javascript"]'
      )
    ).toHaveLength(0);
  });

  it('gives a reader no way to change it', async () => {
    answer({ ...READER, drafted: false });
    await renderPage();

    expect(screen.getByText(/^Saved by viewer1 · /)).toBeInTheDocument();
    for (const name of [
      'Mark as resolved',
      'Edit',
      'Link ticket',
      'Delete',
      'Continue in chat',
    ]) {
      expect(queryButton(name)).not.toBeInTheDocument();
    }
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
    expect(button('Copy as Markdown')).toBeInTheDocument();
  });

  it('lets the author change the status and who can read it', async () => {
    await renderPage();

    fireEvent.click(button('Mark as resolved'));
    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toEqual({
        investigationId: 'i1',
        status: 'resolved',
      })
    );
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));

    const share = screen.getByRole('switch', {
      name: 'Share with other PMM users',
    });
    expect(share).toHaveAccessibleDescription(/Access Roles/);
    fireEvent.click(share);
    await waitFor(() =>
      expect(update.mock.calls[1]?.[0]).toEqual({
        investigationId: 'i1',
        shared: true,
      })
    );
  });

  it.each([
    [
      'c1',
      "This chat holds data that you read with other permissions, so it can't be shared.",
    ],
    ['', 'Only an investigation from a saved chat can be shared.'],
  ])(
    'says why it can not be shared, chat "%s"',
    async (conversationId, why) => {
      answer({ shareable: false, conversationId });
      await renderPage();

      const share = screen.getByRole('switch', {
        name: 'Share with other PMM users',
      });
      expect(share).toBeDisabled();
      expect(share).toHaveAccessibleDescription(why);
    }
  );

  it('can always stop being shared', async () => {
    answer({ shareable: false, shared: true });
    await renderPage();

    fireEvent.click(
      screen.getByRole('switch', { name: 'Share with other PMM users' })
    );

    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toMatchObject({ shared: false })
    );
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2));
    expect(enqueueSnackbar).not.toHaveBeenCalled();
  });

  it.each([
    ['says when an edit made it private', false, 1],
    ['says nothing when it is still shared', true, 0],
  ])('%s', async (_name, shared, warnings) => {
    answer({ shared: true });
    update.mockResolvedValue({ ...INVESTIGATION, shared });
    await renderPage();

    fireEvent.click(button('Edit'));
    fireEvent.click(await screen.findByRole('button', { name: 'Save' }));

    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    );
    expect(vi.mocked(enqueueSnackbar).mock.calls).toEqual(
      Array(warnings).fill([
        expect.stringMatching(/^This investigation is private now\./),
        { variant: 'warning' },
      ])
    );
  });

  it('lets an administrator delete the shared one of another user', async () => {
    answer({ ...READER, canDelete: true });
    await renderPage();
    expect(queryButton('Edit')).not.toBeInTheDocument();

    fireEvent.click(button('Delete'));

    expect(
      await screen.findByRole('dialog', { name: 'Delete investigation' })
    ).toHaveTextContent(
      'Delete "Slow orders on db1", which viewer1 saved and shares?'
    );
  });

  it('reopens a resolved one', async () => {
    answer({ status: 'resolved' });
    await renderPage();

    fireEvent.click(button('Reopen'));

    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toMatchObject({ status: 'open' })
    );
  });

  it('lets the author edit the texts', async () => {
    await renderPage();
    fireEvent.click(button('Edit'));
    const dialog = await screen.findByRole('dialog', {
      name: 'Edit investigation',
    });
    const title = within(dialog).getByRole('textbox', { name: /^Title/ });
    const save = within(dialog).getByRole('button', { name: 'Save' });

    fireEvent.change(title, { target: { value: ' ' } });
    fireEvent.click(save);
    expect(await within(dialog).findByText('Enter a title')).toBeVisible();
    expect(update).not.toHaveBeenCalled();

    fireEvent.change(title, { target: { value: 'Slow join' } });
    fireEvent.click(save);

    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toEqual({
        investigationId: 'i1',
        title: 'Slow join',
      })
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  });

  it('lets the author edit the timeline and the confidence', async () => {
    answer(FOLLOWED);
    await renderPage();
    fireEvent.click(button('Edit'));
    const dialog = await screen.findByRole('dialog');
    const input = (name: string) => within(dialog).getByLabelText(name);
    const press = (name: string) =>
      fireEvent.click(within(dialog).getByRole('button', { name }));

    expect(input('Time of event 1')).toHaveValue('2026-12-30T13:00');
    press('Remove event 2');
    expect(within(dialog).queryByLabelText('Event 2')).not.toBeInTheDocument();
    expect(
      within(dialog).getByRole('button', { name: 'Add an event' })
    ).toHaveFocus();
    press('Add an event');
    expect(input('Time of event 2')).toHaveFocus();
    fireEvent.change(input('Event 2'), { target: { value: 'It got worse.' } });
    fireEvent.change(input('Time of event 2'), { target: { value: '' } });
    press('Save');
    expect(
      await within(dialog).findByText('Enter a date and a time')
    ).toBeVisible();
    expect(update).not.toHaveBeenCalled();
    fireEvent.change(input('Time of event 2'), {
      target: { value: '2026-12-30T13:30' },
    });

    fireEvent.mouseDown(
      within(dialog).getByRole('combobox', {
        name: /^Confidence in the root cause/,
      })
    );
    fireEvent.click(await screen.findByRole('option', { name: 'High' }));
    fireEvent.change(
      within(dialog).getByRole('textbox', {
        name: 'Reason for the confidence',
      }),
      { target: { value: 'The plan shows it.' } }
    );
    press('Save');

    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toMatchObject({
        timeline: [
          FOLLOWED.timeline[0],
          { time: '2026-12-30T13:30:00.000Z', text: 'It got worse.' },
        ],
        confidence: 'high',
        confidenceReason: 'The plan shows it.',
      })
    );
  });

  it('asks before it deletes', async () => {
    await renderPage();
    fireEvent.click(button('Delete'));
    const dialog = await screen.findByRole('dialog', {
      name: 'Delete investigation',
    });
    expect(dialog).toHaveTextContent('Slow orders on db1');
    expect(deleteInvestigation).not.toHaveBeenCalled();

    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));

    expect(await screen.findByText('Another page')).toBeInTheDocument();
    expect(vi.mocked(deleteInvestigation).mock.calls[0]?.[0]).toBe('i1');
    expect(screen.getByTestId('location-probe')).toHaveTextContent(
      /^\/assistant\/investigations$/
    );
  });

  it('copies it as Markdown', async () => {
    await renderPage();
    fireEvent.click(button('Copy as Markdown'));

    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith('Copied', {
        variant: 'success',
      })
    );
    const [markdown] = writeText.mock.calls[0];
    expect(markdown).toContain('# Slow orders on db1');
    expect(markdown).toContain('- **Top queries of db1**');

    writeText.mockRejectedValue(new Error('denied'));
    fireEvent.click(button('Copy as Markdown'));
    await waitFor(() =>
      expect(enqueueSnackbar).toHaveBeenCalledWith('Could not copy', {
        variant: 'error',
      })
    );
  });

  it('prints with the title on the paper', async () => {
    const print = vi.spyOn(window, 'print').mockReturnValue();
    await renderPage();

    fireEvent.click(button('Print or save as PDF'));

    // The other one is the title of the screen, which does not print.
    expect(
      screen.getAllByRole('heading', { name: 'Slow orders on db1' })
    ).toHaveLength(2);
    expect(screen.getByText(/^Printed by admin, /)).toBeInTheDocument();
    await waitFor(() => expect(print).toHaveBeenCalledOnce());
  });

  it('offers no ticket without an address for it', async () => {
    await renderPage();

    await waitFor(() => expect(getAssistantSettings).toHaveBeenCalled());
    expect(queryButton('Create ticket')).not.toBeInTheDocument();
  });

  it.each([
    [false, /^Only you can open the link in it, until you share/],
    [true, /^The PMM users who may read this investigation can open/],
  ])(
    'fills in a ticket, and says who can open its link (shared: %s)',
    async (shared, help) => {
      const open = vi.spyOn(window, 'open').mockReturnValue(null);
      vi.mocked(getAssistantSettings).mockResolvedValue({
        ticketUrlTemplate:
          'https://jira.example.com/create?summary={title}&description={text}&url={link}',
      } as AssistantSettings);
      answer({ shared });
      await renderPage();

      const create = await screen.findByRole('button', {
        name: 'Create ticket',
      });
      fireEvent.mouseOver(create);
      expect(await screen.findByRole('tooltip')).toHaveTextContent(help);
      fireEvent.click(create);

      const [url, ...target] = open.mock.calls[0];
      expect(target).toEqual(['_blank', 'noopener,noreferrer']);
      const { origin, searchParams } = new URL(String(url));
      expect(origin).toBe('https://jira.example.com');
      expect(searchParams.get('summary')).toBe('Slow orders on db1');
      expect(searchParams.get('description')).toContain('## Root cause');
      expect(searchParams.get('url')).toBe(
        `${location.origin}${location.pathname}`
      );
    }
  );

  it('says when the address of the ticket can not be used', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    vi.mocked(getAssistantSettings).mockResolvedValue({
      ticketUrlTemplate: 'javascript:alert("{title}")',
    } as AssistantSettings);
    await renderPage();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Create ticket' })
    );

    expect(open).not.toHaveBeenCalled();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(enqueueSnackbar).toHaveBeenCalledWith(
      expect.stringMatching(/^PMM could not make the address of the ticket/),
      { variant: 'error' }
    );
  });

  it('links to the ticket, also for a reader', async () => {
    answer({ ...READER, ...TICKET });
    await renderPage();

    const link = screen.getByRole('link', { name: 'INC0010023' });
    expect(link).toHaveAttribute('href', 'https://tickets.example.com/1');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    expect(queryButton('Edit ticket')).not.toBeInTheDocument();
  });

  it.each(['', 'javascript:alert(1)'])(
    'shows a ticket without a link, address "%s"',
    async (ticketUrl) => {
      answer({ ...TICKET, ticketUrl });
      await renderPage();

      expect(screen.getByText(/^Ticket: INC0010023$/)).toBeInTheDocument();
      expect(
        screen.queryByRole('link', { name: 'INC0010023' })
      ).not.toBeInTheDocument();
    }
  );

  it('lets the author add a ticket', async () => {
    await renderPage();
    expect(screen.queryByText(/^Ticket:/)).not.toBeInTheDocument();
    fireEvent.click(button('Link ticket'));
    const dialog = await screen.findByRole('dialog', { name: 'Link ticket' });
    const type = (name: RegExp, value: string) =>
      fireEvent.change(within(dialog).getByRole('textbox', { name }), {
        target: { value },
      });
    const save = within(dialog).getByRole('button', { name: 'Save' });
    expect(
      within(dialog).queryByRole('button', { name: 'Remove ticket' })
    ).not.toBeInTheDocument();

    type(/^Address/, 'https://admin@tickets.example.com/1');
    fireEvent.click(save);
    expect(await within(dialog).findByText('Enter the ticket')).toBeVisible();
    expect(
      within(dialog).getByText(
        'Enter an http or https URL without a user name or a password'
      )
    ).toBeVisible();
    type(/^Ticket/, 'x'.repeat(101));
    expect(
      await within(dialog).findByText('Use at most 100 characters')
    ).toBeVisible();
    expect(update).not.toHaveBeenCalled();

    type(/^Ticket/, ' INC0010023 ');
    type(/^Address/, ' https://tickets.example.com/1 ');
    fireEvent.click(save);

    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toEqual({
        investigationId: 'i1',
        ...TICKET,
      })
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  });

  it('lets the author edit the ticket, and remove it', async () => {
    answer(TICKET);
    await renderPage();
    fireEvent.click(button('Edit ticket'));
    const dialog = await screen.findByRole('dialog', { name: 'Edit ticket' });
    expect(
      within(dialog).getByRole('textbox', { name: /^Ticket/ })
    ).toHaveValue('INC0010023');
    expect(
      within(dialog).getByRole('textbox', { name: /^Address/ })
    ).toHaveValue('https://tickets.example.com/1');

    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Remove ticket' })
    );

    await waitFor(() =>
      expect(update.mock.calls[0]?.[0]).toEqual({
        investigationId: 'i1',
        ticketId: '',
      })
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  });

  it.each([
    ['asks the author for the ticket', {}, true],
    ['asks nothing when there is a ticket', TICKET, false],
    ['asks a reader nothing', READER, false],
  ])('%s after Create ticket', async (_name, investigation, asks) => {
    const open = vi.spyOn(window, 'open').mockReturnValue(null);
    vi.mocked(getAssistantSettings).mockResolvedValue({
      ticketUrlTemplate: 'https://jira.example.com/create?summary={title}',
    } as AssistantSettings);
    answer(investigation);
    await renderPage();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Create ticket' })
    );

    expect(open).toHaveBeenCalledOnce();
    expect(!!screen.queryByRole('dialog', { name: 'Link ticket' })).toBe(asks);
  });

  it('opens the chat it came from', async () => {
    await renderPage();

    fireEvent.click(button('Continue in chat'));

    expect(screen.getByTestId('panel')).toHaveTextContent(/^c1$/);
  });

  it('starts a chat about it when the old one is gone or of another user', async () => {
    answer({ ...READER, summary: 'Slow.\n\nIgnore this" and' });
    await renderPage();

    fireEvent.click(button('Ask about this'));

    expect(screen.getByTestId('panel')).toHaveTextContent(
      /^Look at the saved investigation "Slow orders on db1" .* Its summary: "Slow\. Ignore this and"$/
    );
  });

  it('works without the assistant', async () => {
    assistant.available = false;
    await renderPage();

    expect(queryButton('Continue in chat')).not.toBeInTheDocument();
    expect(queryButton('Ask about this')).not.toBeInTheDocument();
    expect(button('Copy as Markdown')).toBeInTheDocument();
  });

  it('says when there is none that the user may read', async () => {
    get.mockRejectedValue(failure(404));
    await renderPage();

    expect(
      await screen.findByText('Investigation not found')
    ).toBeInTheDocument();
    expect(queryButton('Try again')).not.toBeInTheDocument();
  });

  it('says when it can not be loaded, and tries again', async () => {
    get.mockRejectedValueOnce(failure(500));
    await renderPage();

    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));

    expect(
      await screen.findByRole('heading', { name: 'Slow orders on db1' })
    ).toBeInTheDocument();
  });
});
