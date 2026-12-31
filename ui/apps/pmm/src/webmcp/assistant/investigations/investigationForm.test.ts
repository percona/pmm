import { describe, expect, it } from 'vitest';
import {
  EMPTY_VALUES,
  investigationSchema,
  toChanges,
  toContent,
  toValues,
} from './investigationForm';

const ZONE = 'America/New_York';
const content = {
  title: 'Slow orders',
  summary: 'It is slow.',
  timeline: [
    { time: '2026-12-30T14:05:42Z', text: 'It got slow.' },
    // The second 1:30 of that night, after the clocks went back.
    { time: '2026-11-01T06:30:00Z', text: 'Backup.' },
  ],
  rootCause: '',
  confidence: 'low' as const,
  confidenceReason: 'A guess.',
  fix: '',
};

it('shows the times on the clock of the user, and saves what did not change as it was', () => {
  const values = toValues(content, ZONE);

  expect(values.timeline.map(({ time }) => time)).toEqual([
    '2026-12-30T09:05',
    '2026-11-01T01:30',
  ]);
  expect(toContent(values, ZONE)).toEqual(content);
});

it('saves a changed time as an instant', () => {
  const values = toValues(content, ZONE);
  values.timeline[0].time = '2026-07-01T09:00';

  expect(toContent(values, ZONE).timeline[0]).toEqual({
    time: '2026-07-01T13:00:00.000Z',
    text: 'It got slow.',
  });
});

it('has no reason without a confidence', () => {
  const values = { ...toValues(content, ZONE), confidence: 'none' as const };

  expect(toContent(values, ZONE)).toMatchObject({
    confidence: '',
    confidenceReason: '',
  });
});

it('saves only what changed', () => {
  const saved = toValues(content, ZONE);

  expect(toChanges(saved, saved, ZONE)).toEqual({});
  expect(
    toChanges({ ...saved, fix: 'Add it.', confidence: 'none' }, saved, ZONE)
  ).toEqual({ fix: 'Add it.', confidence: '', confidenceReason: '' });
  expect(
    toChanges({ ...saved, timeline: [saved.timeline[1]] }, saved, ZONE)
  ).toEqual({ timeline: [content.timeline[1]] });
});

describe('investigationSchema', () => {
  const parse = (timeline: object[]) =>
    investigationSchema.safeParse({ ...EMPTY_VALUES, title: 'x', timeline });

  it('leaves out events without a text', () => {
    const { data } = parse([
      { time: '2026-12-30T09:05', text: ' ' },
      { time: '', text: '' },
      { time: '2026-12-30T09:05', text: ' It got\nslow. ' },
    ]);

    expect(data?.timeline).toEqual([
      { time: '2026-12-30T09:05', text: 'It got slow.' },
    ]);
  });

  it.each([
    [
      { time: '', text: 'x' },
      ['timeline', 0, 'time'],
      'Enter a date and a time',
    ],
    [
      { time: '2026-12-30T09:05', text: 'x'.repeat(501) },
      ['timeline', 0, 'text'],
      'Use at most 500 characters',
    ],
  ])('refuses an event such as %j', (event, path, message) => {
    expect(parse([event]).error?.issues).toMatchObject([{ path, message }]);
  });
});
