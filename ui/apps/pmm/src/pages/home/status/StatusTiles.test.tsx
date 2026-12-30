import { render, screen, waitFor } from '@testing-library/react';
import { getMetricsDatasourceUid, queryInstant } from 'api/metrics';
import { getProblems } from 'api/problems';
import type { Problem, Problems, ProblemSeverity } from 'types/problems.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SERVICES_REPORTING, StatusTiles } from './StatusTiles';

vi.mock('api/metrics');
vi.mock('api/problems');

const END = new Date('2026-12-30T14:20:00Z');

const problemsOf = (...severities: ProblemSeverity[]): Problem[] =>
  severities.map((severity) => ({ severity, source: 'alert', what: severity }));
const found = (
  problems: Problem[],
  fields: Partial<Problems> = {}
): Problems => ({ problems, total: problems.length, skipped: [], ...fields });

const renderTiles = () =>
  render(wrapWithQueryProvider(<StatusTiles end={END} />));

const tile = (name: string) => screen.getByRole('group', { name });
const expectTiles = (values: Record<string, string>) =>
  waitFor(() =>
    expect(
      Object.fromEntries(
        Object.keys(values).map((name) => [
          name,
          tile(name).textContent?.replace(name, ''),
        ])
      )
    ).toEqual(values)
  );

beforeEach(() => {
  vi.mocked(getProblems).mockReset().mockResolvedValue(found([]));
  vi.mocked(getMetricsDatasourceUid).mockReset().mockResolvedValue('uid1');
  vi.mocked(queryInstant)
    .mockReset()
    .mockResolvedValue([{ labels: {}, value: 7 }]);
});

describe('StatusTiles', () => {
  it('counts the problems of each level, and the services', async () => {
    vi.mocked(getProblems).mockResolvedValue(
      found(problemsOf('critical', 'error', 'warning', 'notice', 'notice'))
    );
    renderTiles();

    await expectTiles({
      'Critical and errors': '2',
      Warnings: '1',
      Notices: '2',
      'Services reporting': '7',
    });
    expect(queryInstant).toHaveBeenCalledWith(
      'uid1',
      SERVICES_REPORTING,
      END.getTime() / 1000,
      expect.any(AbortSignal)
    );
    expect(screen.queryByText(/^Not fully checked/)).not.toBeInTheDocument();
  });

  it('shows zeros when all is well', async () => {
    vi.mocked(queryInstant).mockResolvedValue([]);
    renderTiles();

    await expectTiles({
      'Critical and errors': '0',
      Warnings: '0',
      Notices: '0',
      'Services reporting': '0',
    });
  });

  it('does not pass a cut list for the whole', async () => {
    vi.mocked(getProblems).mockResolvedValue(
      found(problemsOf('critical', 'warning', 'warning'), { total: 9 })
    );
    renderTiles();

    await expectTiles({
      'Critical and errors': '1',
      Warnings: '2+',
      Notices: 'Unknown',
    });
  });

  it('names what was not checked', async () => {
    vi.mocked(getProblems).mockResolvedValue(
      found([], {
        skipped: [
          { source: 'advisor', reason: 'needs PMM administrator' },
          { source: 'query', reason: 'it failed' },
          { source: 'query', reason: 'it failed again' },
        ],
      })
    );
    renderTiles();

    const note = await screen.findByText(
      'Not fully checked: Advisors, Query Analytics.'
    );
    expect(tile('Critical and errors')).toHaveAccessibleDescription(
      note.textContent ?? ''
    );
    expect(tile('Services reporting')).not.toHaveAccessibleDescription();
  });

  it('says that it does not know after a failure', async () => {
    vi.mocked(getProblems).mockRejectedValue(new Error('failed'));
    vi.mocked(queryInstant).mockRejectedValue(new Error('failed'));
    renderTiles();

    await expectTiles({
      'Critical and errors': 'Unknown',
      Warnings: 'Unknown',
      Notices: 'Unknown',
      'Services reporting': 'Unknown',
    });
  });
});
