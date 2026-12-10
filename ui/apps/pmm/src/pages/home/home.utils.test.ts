import { describe, expect, it } from 'vitest';
import { View } from 'types/home.types';
import {
  formatAgo,
  firstSentence,
  formatValue,
  isCompleteView,
  ownRange,
  parseRange,
  qanQueryUrl,
  qanServiceUrl,
  resolveWindow,
  severityCounts,
  splitLead,
  stepFor,
  viewWindow,
} from './home.utils';

describe('parseRange', () => {
  it('returns milliseconds', () => {
    expect(parseRange('15m')).toBe(900000);
    expect(parseRange('24h')).toBe(86400000);
    expect(parseRange('90m')).toBe(5400000);
  });

  it.each(['4m', '25h', 'abc', '1h30m', '300s', '0.5h', ' 15m', ''])(
    'returns undefined for %j, as the server refuses it',
    (expr) => {
      expect(parseRange(expr)).toBeUndefined();
    }
  );
});

describe('viewWindow', () => {
  const to = new Date('2026-01-01T12:00:00Z');
  const page = { from: new Date(to.getTime() - 3600000), to };
  const view = (range?: string): View => ({ title: 'T', range, blocks: [] });

  it('uses the view range, ending with the page window', () => {
    expect(viewWindow(view('15m'), page)).toEqual({
      from: new Date(to.getTime() - 900000),
      to,
    });
    expect(ownRange(view('15m'))).toBe('15m');
  });

  it('falls back to the page window without a valid range of its own', () => {
    expect(viewWindow(view(), page)).toBe(page);
    expect(viewWindow(view('1h30m'), page)).toBe(page);
    expect(ownRange(view('1h30m'))).toBeUndefined();
  });
});

describe('isCompleteView', () => {
  const block = { id: 'b1', type: 'text' as const, text: 'x' };

  it('needs a title and a block', () => {
    expect(isCompleteView({ title: 'T', blocks: [block] })).toBe(true);
    expect(isCompleteView({ title: ' ', blocks: [block] })).toBe(false);
    expect(isCompleteView({ title: 'T', blocks: [] })).toBe(false);
    expect(isCompleteView(null)).toBe(false);
  });
});

describe('resolveWindow', () => {
  it('ends now and starts a range earlier', () => {
    const now = new Date('2026-01-01T12:00:00Z');
    const w = resolveWindow('1h', now);
    expect(w.to).toEqual(now);
    expect(w.from).toEqual(new Date('2026-01-01T11:00:00Z'));
  });
});

describe('stepFor', () => {
  it('is max(15, ceil(seconds / 200))', () => {
    const to = new Date('2026-01-01T12:00:00Z');
    expect(stepFor({ from: new Date(to.getTime() - 3600000), to })).toBe(18);
    expect(stepFor({ from: new Date(to.getTime() - 900000), to })).toBe(15);
  });
});

describe('formatValue', () => {
  it('formats percentunit and bytes', () => {
    expect(formatValue(0.953, 'percentunit')).toBe('95.3%');
    expect(formatValue(1536, 'bytes')).toBe('1.5 KiB');
  });

  it('formats seconds, percent and plain numbers', () => {
    expect(formatValue(0.25, 's')).toBe('250 ms');
    expect(formatValue(12.34, 'percent')).toBe('12.3%');
    expect(formatValue(1234567)).toBe('1.23M');
    expect(formatValue(3)).toBe('3');
  });
});

describe('qanQueryUrl', () => {
  it('matches the shape of qanQueryURL in links.go', () => {
    const w = {
      from: new Date(1700000000000),
      to: new Date(1700003600000),
    };
    expect(qanQueryUrl('shop-mysql', 'QID-AAA', w)).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?filter_by=QID-AAA&from=1700000000000&query_selected=true&to=1700003600000&var-service_name=shop-mysql'
    );
    expect(qanQueryUrl('shop-mysql', 'QID-AAA', w, 'explain')).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?details_tab=explain&filter_by=QID-AAA&from=1700000000000&query_selected=true&to=1700003600000&var-service_name=shop-mysql'
    );
  });
});

describe('qanServiceUrl', () => {
  it('links the service over the window without a selected query', () => {
    const w = {
      from: new Date(1700000000000),
      to: new Date(1700003600000),
    };
    const url = qanServiceUrl('pg-orders-02', w);

    expect(url).toContain('var-service_name=pg-orders-02');
    expect(url).toContain('from=1700000000000');
    expect(url).toContain('to=1700003600000');
    expect(url).not.toContain('filter_by');
    expect(url).not.toContain('query_selected');
  });
});

describe('formatAgo', () => {
  const now = new Date('2026-12-04T12:00:00Z');

  it.each([
    ['2026-12-04T11:48:00Z', '12 min'],
    ['2026-12-04T09:00:00Z', '3 h'],
    ['2026-12-01T12:00:00Z', '3 d'],
    ['2026-12-04T11:59:30Z', 'just now'],
    ['bad', ''],
  ])('formats %s as %s', (since, expected) => {
    expect(formatAgo(since, now)).toBe(expected);
  });
});

describe('splitLead', () => {
  it('splits the first paragraph from the rest', () => {
    expect(splitLead('**Likely cause:** x.\n\nMore.\n\nEnd.')).toEqual({
      lead: '**Likely cause:** x.',
      rest: 'More.\n\nEnd.',
    });
  });

  it('leaves the rest empty for a single paragraph', () => {
    expect(splitLead('One paragraph.')).toEqual({
      lead: 'One paragraph.',
      rest: '',
    });
  });
});

describe('severityCounts', () => {
  it('groups severities the way the problem list colours them', () => {
    const problem = (severity: string) => ({
      severity,
      service: '',
      node: '',
      what: '',
      source: '',
      since: '',
      url: '',
    });
    const problems = ['critical', 'error', 'warning', 'notice', 'info', ''].map(
      problem
    );

    expect(severityCounts(problems)).toEqual({
      critical: 2,
      warnings: 1,
      notices: 3,
    });
  });
});

describe('firstSentence', () => {
  it('strips markdown and keeps the first sentence', () => {
    expect(
      firstSentence('**Likely cause:** a burst from `demo-hold`. More text.')
    ).toBe('Likely cause: a burst from demo-hold.');
    expect(firstSentence('- [Link](http://x) here! Then')).toBe('Link here!');
  });

  it('keeps underscores inside words', () => {
    expect(firstSentence('Slow `pg_stat_activity` query.')).toBe(
      'Slow pg_stat_activity query.'
    );
    expect(firstSentence('**Dead tuples** in __pgbench_accounts__ grew.')).toBe(
      'Dead tuples in pgbench_accounts grew.'
    );
  });

  it('cuts a long text with an ellipsis', () => {
    const out = firstSentence('a'.repeat(300));
    expect(out).toHaveLength(160);
    expect(out.endsWith('…')).toBe(true);
  });

  it('returns an empty string for an empty text', () => {
    expect(firstSentence('')).toBe('');
  });
});
