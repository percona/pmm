import { expect, TestInfo } from '@playwright/test';

// A failed test whose retry skips counts as passed, so only a first attempt may skip.
export const skipUnless = (testInfo: TestInfo, met: boolean, reason: string) => {
  if (testInfo.retry > 0) expect(met, reason).toBe(true);

  testInfo.skip(!met, reason);
};
