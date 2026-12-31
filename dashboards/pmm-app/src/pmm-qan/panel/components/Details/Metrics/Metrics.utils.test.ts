import { formatMilliseconds, formatRange, getPerQueryValue } from './Metrics.utils';

describe('Metrics.utils::', () => {
  it('formatRange', () => {
    expect(formatRange('(0 - 30)')).toBe('0ms - 30ms');
    expect(formatRange('(300 - 1000)')).toBe('300ms - 1s');
    expect(formatRange('(300 - 1000)')).toBe('300ms - 1s');
    expect(formatRange('(10000 - 43700)')).toBe('10s - 44s');
  });

  it('formatMilliseconds', () => {
    expect(formatMilliseconds('300')).toBe('300ms');
    expect(formatMilliseconds('312')).toBe('312ms');
    expect(formatMilliseconds('1000')).toBe('1s');
    expect(formatMilliseconds('1200')).toBe('1s');
    expect(formatMilliseconds('1600')).toBe('2s');
    expect(formatMilliseconds('31622')).toBe('32s');
  });

  it('getPerQueryValue', () => {
    expect(getPerQueryValue(1080, 8)).toBe('135.00');
    expect(getPerQueryValue('3', '2')).toBe('1.50');
    // The API omits `sum` when it is 0 (PMM-16125).
    expect(getPerQueryValue(undefined, 8)).toBe('0.00');
    expect(getPerQueryValue(0, 8)).toBe('0.00');
    expect(getPerQueryValue(10, 0)).toBe('0.00');
    expect(getPerQueryValue(10, undefined)).toBe('0.00');
  });
});
