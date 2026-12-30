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
import { useState } from 'react';
import type { Pin } from 'types/assistant.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import {
  LocationProbe,
  wrapWithQueryProvider,
  wrapWithSettings,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { PageRange } from '../pages/pageContent';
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

const pagePin = (pinId: string, title: string, content: string): Pin => ({
  pinId,
  title,
  block: '',
  page: {
    pageId: `page-${pinId}`,
    title,
    content,
    revision: 1,
    pinId,
    textsShareable: true,
    createdAt: NOW.toISOString(),
    updatedAt: NOW.toISOString(),
  },
  createdAt: NOW.toISOString(),
});
const page = (pinId: string, title: string, ...blocks: object[]) =>
  pagePin(
    pinId,
    title,
    JSON.stringify({
      range: '6h',
      blocks: blocks.map((block, i) => ({ id: `b${i}`, ...block })),
    })
  );
const text = (text: string) => ({
  type: 'text',
  text,
  written_at: NOW.toISOString(),
});

// What Home does with the time range and Refresh.
const Section = ({ range }: { range?: PageRange }) => {
  const [end, setEnd] = useState(NOW);
  return (
    <>
      <button onClick={() => setEnd(new Date())}>Refresh</button>
      <PinnedBlocks range={range} end={end} />
      <LocationProbe />
    </>
  );
};

const renderSection = (range?: PageRange) =>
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
        wrapWithSettings(<Section range={range} />, {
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

  it('reads the data again for another end, and keeps the last until it is there', async () => {
    vi.mocked(listPins).mockResolvedValue([uptime]);
    renderSection();
    await card('Uptime');
    let answer = () => {};
    vi.mocked(queryInstant).mockImplementation(
      () =>
        new Promise((resolve) => {
          answer = () => resolve([{ labels: {}, value: 43 }]);
        })
    );
    vi.setSystemTime(NOW.getTime() + 60_000);

    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));

    await waitFor(() =>
      expect(queryInstant).toHaveBeenLastCalledWith(
        'uid1',
        expect.any(String),
        END + 60,
        expect.any(AbortSignal)
      )
    );
    const group = screen.getByRole('group', { name: 'Uptime' });
    expect(group).toHaveTextContent('42');
    answer();
    await waitFor(() => expect(group).toHaveTextContent('43'));
    expect(group).toHaveTextContent('Last 1 hour, until 14:21');
  });

  it('shows another range, but not for a fixed period', async () => {
    renderSection('24h');

    expect(await card('Uptime')).toHaveTextContent('Last 1 day, until 14:20');
    expect(await card('Load')).toHaveTextContent(
      'Dec 29, 10:00 to Dec 29, 12:00'
    );
    expect(await card('Load')).toHaveTextContent('Fixed period');
  });

  it('replaces both ends of a period that follows the present', async () => {
    vi.mocked(listPins).mockResolvedValue([
      pin('p1', 'Yesterday', { period_from: 'now-2d', period_to: 'now-1d' }),
    ]);
    renderSection('15m');

    expect(await card('Yesterday')).toHaveTextContent(
      'Last 15 minutes, until 14:20'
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

  it('unpins, and keeps the focus in the list', async () => {
    renderSection();
    await card('Uptime');
    vi.mocked(listPins).mockResolvedValue([load, memory]);

    await choose('Uptime', 'Unpin');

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

  describe('pages', () => {
    const report = page(
      'p4',
      'Weekly report',
      text('# Report\n\n**db1** is slow. It needs an index.'),
      { type: 'top_queries', title: 'Queries', service_name: 'db1' },
      { type: 'stat', title: 'Connections', query: 'conn' },
      { type: 'stat', title: 'Later one', query: 'later' }
    );

    it('stand in the same list, in short and with the data of their range', async () => {
      vi.mocked(listPins).mockResolvedValue([uptime, report, memory]);
      renderSection();

      const group = await card('Weekly report');
      expect(titles()).toEqual(['Uptime', 'Weekly report', 'Memory']);
      expect(group).toHaveTextContent('db1 is slow.');
      expect(group).not.toHaveTextContent('It needs an index.');
      expect(group).toHaveTextContent('Connections');
      expect(group).toHaveTextContent('42');
      expect(group).toHaveTextContent('Last 6 hours, until 14:20');
      expect(group).not.toHaveTextContent('Later one');

      fireEvent.click(
        within(group).getByRole('link', { name: 'Open Weekly report' })
      );
      expect(screen.getByTestId('location-probe')).toHaveTextContent(
        '/assistant/pages/page-p4'
      );
    });

    it('follow the chosen range, except for a fixed period', async () => {
      vi.mocked(listPins).mockResolvedValue([
        report,
        page('p5', 'Incident', {
          type: 'stat',
          title: 'Then',
          query: 'then',
          period_from: '2026-12-29T10:00:00Z',
          period_to: '2026-12-29T12:00:00Z',
        }),
      ]);
      renderSection('15m');

      expect(await card('Weekly report')).toHaveTextContent(
        'Last 15 minutes, until 14:20'
      );
      expect(await card('Incident')).toHaveTextContent(
        'Dec 29, 10:00 to Dec 29, 12:00'
      );
      expect(await card('Incident')).toHaveTextContent('Fixed period');
    });

    it('keep an error in their own card', async () => {
      vi.mocked(queryInstant).mockImplementation(async (_, expr) => {
        if (expr.includes('conn')) {
          throw new Error('failed');
        }
        return [{ labels: {}, value: 42 }];
      });
      vi.mocked(listPins).mockResolvedValue([
        pagePin('p5', 'Newer', '{"range":"6h","blocks":{}}'),
        pagePin('p6', 'Broken', 'not JSON'),
        report,
        uptime,
      ]);
      renderSection();

      const unreadable =
        "This page comes from another version of PMM and can't be shown.";
      expect(await card('Newer')).toHaveTextContent(unreadable);
      expect(await card('Broken')).toHaveTextContent(unreadable);
      expect(await card('Weekly report')).toHaveTextContent('db1 is slow.');
      expect(await card('Weekly report')).toHaveTextContent(
        'PMM could not load this:'
      );
      expect(await card('Uptime')).toHaveTextContent('42');
    });

    it('show without a text or a chart', async () => {
      vi.mocked(listPins).mockResolvedValue([page('p5', 'Empty')]);
      renderSection();

      expect(
        within(await card('Empty')).getByRole('link', { name: 'Open Empty' })
      ).toBeInTheDocument();
      expect(queryInstant).not.toHaveBeenCalled();
    });

    it('can be moved and unpinned, but not renamed', async () => {
      vi.mocked(listPins).mockResolvedValue([uptime, report]);
      renderSection();

      fireEvent.click(
        await screen.findByRole('button', { name: 'Actions for Weekly report' })
      );
      expect(
        (await screen.findAllByRole('menuitem')).map(
          ({ textContent }) => textContent
        )
      ).toEqual(['Move earlier', 'Move later', 'Unpin']);
      fireEvent.click(screen.getByRole('menuitem', { name: 'Unpin' }));

      await waitFor(() =>
        expect(vi.mocked(deletePin).mock.calls[0]?.[0]).toBe('p4')
      );
    });
  });
});
