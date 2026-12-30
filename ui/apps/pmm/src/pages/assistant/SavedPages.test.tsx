import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { deletePage, listPages } from 'api/assistant';
import type { AssistantPage } from 'types/assistant.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SavedPages } from './SavedPages';

vi.mock('api/assistant');

const page = (
  n: number,
  fields: Partial<AssistantPage> = {}
): AssistantPage => ({
  pageId: `p${n}`,
  title: `Page ${n}`,
  content: '',
  revision: 1,
  pinId: '',
  textsShareable: true,
  createdAt: '2026-12-28T10:00:00Z',
  updatedAt: '2026-12-29T10:00:00Z',
  ...fields,
});

const renderSection = () =>
  render(
    <TestWrapper>{wrapWithQueryProvider(<SavedPages max={2} />)}</TestWrapper>
  );
const links = () => screen.findAllByRole('link');
const confirmDelete = async (title: string) => {
  fireEvent.click(
    await screen.findByRole('button', { name: `Delete ${title}` })
  );
  const dialog = await screen.findByRole('dialog', { name: 'Delete page' });
  expect(deletePage).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole('button', { name: 'Delete page' }));
  return dialog;
};

beforeEach(() => {
  vi.useFakeTimers({
    now: new Date('2026-12-30T14:20:00Z'),
    toFake: ['Date'],
  });
  vi.mocked(listPages)
    .mockReset()
    .mockResolvedValue([page(1, { pinId: 'pin1' }), page(2), page(3)]);
  vi.mocked(deletePage).mockReset().mockResolvedValue();
});
afterEach(() => vi.useRealTimers());

describe('SavedPages', () => {
  it('links to each page, with its last change and whether it is pinned', async () => {
    renderSection();

    const [first, second, ...others] = await links();
    expect(first).toHaveAttribute('href', '/assistant/pages/p1');
    expect(first).toHaveTextContent('Page 1Changed Dec 29, 10:00 · Pinned');
    expect(second).toHaveTextContent(/^Page 2Changed Dec 29, 10:00$/);
    expect(others).toEqual([]);
    expect(
      screen.getByText(/^PMM deletes a page 90 days after its last change/)
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Show all 3' }));

    expect(await links()).toHaveLength(3);
  });

  it('deletes a page only after a confirmation that says what goes with it', async () => {
    renderSection();
    await links();
    vi.mocked(listPages).mockResolvedValue([page(2)]);

    const dialog = await confirmDelete('Page 1');

    expect(dialog).toHaveTextContent(
      `Delete "Page 1"? Its pin goes too, and its links stop working. This can't be undone.`
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(vi.mocked(deletePage).mock.calls[0]?.[0]).toBe('p1');
    expect(await links()).toHaveLength(1);
  });

  it('keeps the page and the dialog when it can not be deleted', async () => {
    vi.mocked(deletePage).mockRejectedValue(new Error('failed'));
    renderSection();

    const dialog = await confirmDelete('Page 1');

    await waitFor(() => expect(deletePage).toHaveBeenCalledOnce());
    await waitFor(() =>
      expect(
        within(dialog).getByRole('button', { name: 'Delete page' })
      ).toBeEnabled()
    );
    expect(dialog).toBeInTheDocument();
  });

  it('says how to get a page', async () => {
    vi.mocked(listPages).mockResolvedValue([]);
    renderSection();

    expect(await screen.findByText(/^No pages yet\./)).toBeInTheDocument();
  });

  it('tries again when the pages can not be read', async () => {
    vi.mocked(listPages).mockRejectedValueOnce(new Error('failed'));
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }));

    expect(await links()).toHaveLength(2);
  });
});
