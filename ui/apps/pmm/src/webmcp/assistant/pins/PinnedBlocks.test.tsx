import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { deletePin, listPins, renamePin, reorderPins } from 'api/assistant';
import { getMetricsDatasourceUid, queryInstant, queryRange } from 'api/metrics';
import { AxiosError, type AxiosResponse } from 'axios';
import type { Pin } from 'types/assistant.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { wrapWithQueryProvider, wrapWithSettings } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { PinnedBlocks } from './PinnedBlocks';

vi.mock('api/assistant');
vi.mock('api/metrics');

const NOW = new Date('2026-12-30T14:20:00Z');
const END = NOW.getTime() / 1000;

const pin = (pinId: string, title: string, input: object): Pin => ({
  pinId,
  title,
  block: JSON.stringify({
    type: 'stat',
    title: 'As drawn',
    query: pinId,
    ...input,
  }),
  createdAt: NOW.toISOString(),
});
const uptime = pin('p1', 'Uptime', { period_from: 'now-3600s' });
const load = pin('p2', 'Load', {
  period_from: '2026-12-29T10:00:00Z',
  period_to: '2026-12-29T12:00:00Z',
});
const memory = pin('p3', 'Memory', { period_from: 'now-3600s' });

const renderSection = () =>
  render(
    <TestWrapper
      userContext={{
        isLoading: false,
        user: {
          ...TEST_USER_ADMIN,
          preferences: { ...TEST_USER_ADMIN.preferences, timezone: 'UTC' },
        },
      }}
    >
      {wrapWithQueryProvider(
        wrapWithSettings(<PinnedBlocks />, {
          frontend: { datasources: { Metrics: { uid: 'uid1' } } },
        })
      )}
    </TestWrapper>
  );

// A card of a pin, once its data is there or failed.
const card = async (name: string) => {
  const group = await screen.findByRole('group', { name });
  await waitFor(() =>
    expect(within(group).queryByRole('status')).not.toBeInTheDocument()
  );
  return group;
};
const titles = () =>
  within(screen.getByRole('list', { name: 'Pinned' }))
    .getAllByRole('button', { name: /^Actions for/ })
    .map((button) =>
      button.getAttribute('aria-label')?.replace('Actions for ', '')
    );
const choose = async (title: string, action: string) => {
  fireEvent.click(
    await screen.findByRole('button', { name: `Actions for ${title}` })
  );
  fireEvent.click(await screen.findByRole('menuitem', { name: action }));
};

beforeEach(() => {
  vi.useFakeTimers({ now: NOW, toFake: ['Date'] });
  vi.mocked(listPins).mockReset().mockResolvedValue([uptime, load, memory]);
  vi.mocked(renamePin).mockReset().mockResolvedValue();
  vi.mocked(reorderPins).mockReset().mockResolvedValue();
  vi.mocked(deletePin).mockReset().mockResolvedValue();
  vi.mocked(getMetricsDatasourceUid).mockReset().mockResolvedValue('uid1');
  vi.mocked(queryRange).mockReset().mockResolvedValue([]);
  vi.mocked(queryInstant)
    .mockReset()
    .mockResolvedValue([{ labels: {}, value: 42 }]);
});

afterEach(() => vi.useRealTimers());

describe('PinnedBlocks', () => {
  it('shows the pins in their order, with their names and the data of now', async () => {
    renderSection();

    expect(await card('Uptime')).toHaveTextContent('42');
    expect(await card('Uptime')).toHaveTextContent('Last 1 hour, until 14:20');
    expect(await card('Uptime')).not.toHaveTextContent('Fixed period');
    expect(titles()).toEqual(['Uptime', 'Load', 'Memory']);
    expect(queryInstant).toHaveBeenCalledWith(
      'uid1',
      expect.stringContaining('p1'),
      END,
      expect.any(AbortSignal)
    );
    expect(
      screen.queryByRole('button', { name: /pin to/i })
    ).not.toBeInTheDocument();
  });

  it('says that a period does not move', async () => {
    renderSection();

    expect(await card('Load')).toHaveTextContent(
      'Dec 29, 10:00 to Dec 29, 12:00'
    );
    expect(await card('Load')).toHaveTextContent('Fixed period');
  });

  it('reads the data again on request', async () => {
    renderSection();
    await card('Uptime');
    vi.mocked(queryInstant).mockResolvedValue([{ labels: {}, value: 43 }]);

    fireEvent.click(await screen.findByRole('button', { name: 'Refresh' }));

    await waitFor(async () =>
      expect(await card('Uptime')).toHaveTextContent('43')
    );
  });

  it('tells no data from an error, and keeps the other cards', async () => {
    vi.mocked(queryInstant).mockImplementation(async (_, expr) => {
      if (expr.includes('p1')) {
        return [];
      }
      if (expr.includes('p2')) {
        throw new AxiosError('failed', undefined, undefined, undefined, {
          status: 422,
          data: { error: 'cannot parse' },
        } as AxiosResponse);
      }
      return [{ labels: {}, value: 42 }];
    });
    renderSection();

    expect(await screen.findByText('No data in this period.')).toBeVisible();
    expect(await card('Uptime')).toHaveTextContent('No data in this period.');
    expect(await card('Load')).toHaveTextContent(
      'PMM could not load this: the query failed: cannot parse'
    );
    expect(await card('Memory')).toHaveTextContent('42');
    // A card without data can still be removed.
    expect(titles()).toEqual(['Uptime', 'Load', 'Memory']);
  });

  it('shows an error for a pin that this version of PMM does not know', async () => {
    vi.mocked(listPins).mockResolvedValue([
      { ...uptime, block: '{"type":"map","title":"x"}' },
    ]);
    renderSection();

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'PMM could not load this: type: must be one of'
    );
    expect(queryInstant).not.toHaveBeenCalled();
  });

  it('moves a pin', async () => {
    renderSection();

    await choose('Load', 'Move earlier');
    await waitFor(() =>
      expect(vi.mocked(reorderPins).mock.calls[0]?.[0]).toEqual([
        'p2',
        'p1',
        'p3',
      ])
    );
    await waitFor(() => expect(listPins).toHaveBeenCalledTimes(2));

    await choose('Load', 'Move later');
    await waitFor(() =>
      expect(vi.mocked(reorderPins).mock.calls[1]?.[0]).toEqual([
        'p1',
        'p3',
        'p2',
      ])
    );
  });

  it('moves the first and last pin only inward', async () => {
    renderSection();

    fireEvent.click(
      await screen.findByRole('button', { name: 'Actions for Uptime' })
    );

    expect(
      await screen.findByRole('menuitem', { name: 'Move earlier' })
    ).toHaveAttribute('aria-disabled', 'true');
    expect(
      screen.getByRole('menuitem', { name: 'Move later' })
    ).not.toHaveAttribute('aria-disabled');
  });

  it('renames a pin', async () => {
    renderSection();

    await choose('Uptime', 'Rename');
    const dialog = await screen.findByRole('dialog', { name: 'Rename pin' });
    fireEvent.change(within(dialog).getByRole('textbox', { name: 'Name' }), {
      target: { value: ' Uptime of db1 ' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save' }));

    await waitFor(() =>
      expect(vi.mocked(renamePin).mock.calls[0]?.[0]).toEqual({
        pinId: 'p1',
        title: 'Uptime of db1',
      })
    );
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
  });

  it('removes a pin and keeps the focus in the list', async () => {
    renderSection();
    await card('Uptime');
    vi.mocked(listPins).mockResolvedValue([load, memory]);

    await choose('Uptime', 'Remove');

    await waitFor(() => expect(titles()).toEqual(['Load', 'Memory']));
    expect(vi.mocked(deletePin).mock.calls[0]?.[0]).toBe('p1');
    await waitFor(() =>
      expect(screen.getByRole('list', { name: 'Pinned' })).toHaveFocus()
    );
  });

  it('says how to get a pin', async () => {
    vi.mocked(listPins).mockResolvedValue([]);
    renderSection();

    expect(await screen.findByText(/^Pin a chart/)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Refresh' })
    ).not.toBeInTheDocument();
  });

  it('tries again when the list can not be read', async () => {
    vi.mocked(listPins).mockRejectedValueOnce(new Error('failed'));
    renderSection();

    expect(
      await screen.findByText('PMM could not load your pins.')
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

    expect(await card('Uptime')).toBeInTheDocument();
  });
});
