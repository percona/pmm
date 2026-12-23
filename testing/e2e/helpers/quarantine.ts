import path from 'path';
import type { TestInfo } from '@playwright/test';
import quarantined from '../quarantine.json';

// Entries are added from the Tests page on GitHub Pages. `test` is the test's `id` annotation,
// its PMM-T key, its title, or `<file> › <title>` as the Tests page shows it; the test runs again from the day after `until`.
export interface QuarantineEntry {
  test: string;
  until: string;
  reason: string;
  by?: string;
}

export const testIds = (testInfo: TestInfo): string[] => [
  ...testInfo.annotations.filter((a) => a.type === 'id' && a.description).map((a) => a.description as string),
  ...(testInfo.title.match(/PMM-T\d+/g) ?? []),
  testInfo.title,
  `${path.relative(testInfo.config.rootDir, testInfo.file).split(path.sep).join('/')} › ${testInfo.title}`,
];

export const quarantineFor = (testInfo: TestInfo, today = new Date().toISOString().slice(0, 10)) => {
  const ids = testIds(testInfo);

  return (quarantined as QuarantineEntry[]).find((entry) => ids.includes(entry.test) && entry.until >= today);
};
