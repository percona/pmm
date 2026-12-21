import { renderHook } from '@testing-library/react';
import type { FC, PropsWithChildren } from 'react';
import type { UserPreferences } from 'types/user.types';
import { TestWrapper } from 'utils/testWrapper';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { useTimezone } from './useTimezone';

const BROWSER_ZONE = 'America/Sao_Paulo';

const renderTimezone = (preferences: UserPreferences) => {
  const wrapper: FC<PropsWithChildren> = ({ children }) => (
    <TestWrapper
      userContext={{
        user: { ...TEST_USER_ADMIN, preferences },
        isLoading: false,
      }}
    >
      {children}
    </TestWrapper>
  );

  return renderHook(() => useTimezone(), { wrapper }).result.current;
};

describe('useTimezone', () => {
  beforeEach(() => {
    const resolvedOptions = Intl.DateTimeFormat.prototype.resolvedOptions;
    vi.spyOn(
      Intl.DateTimeFormat.prototype,
      'resolvedOptions'
    ).mockImplementation(function (this: Intl.DateTimeFormat) {
      return { ...resolvedOptions.call(this), timeZone: BROWSER_ZONE };
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it.each([
    ['no', {}],
    ['an empty', { timezone: '' }],
  ])(
    "uses the browser's zone, Grafana's default, with %s preference",
    (_, preferences) => {
      expect(renderTimezone(preferences)).toBe(BROWSER_ZONE);
    }
  );

  it('keeps a chosen zone', () => {
    expect(renderTimezone({ timezone: 'Asia/Tokyo' })).toBe('Asia/Tokyo');
  });
});
