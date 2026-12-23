import fs from 'fs';
import path from 'path';
import type { TestInfo } from '@playwright/test';

// The CLI suite reads the e2e list, so the Tests page has one quarantine file. Same keys as e2e/helpers/quarantine.ts.
const listFile = path.resolve(__dirname, '../../e2e/quarantine.json');

interface QuarantineEntry {
  test: string;
  until: string;
  reason: string;
  by?: string;
}

const entries = (): QuarantineEntry[] => {
  if (!fs.existsSync(listFile)) return [];

  return JSON.parse(fs.readFileSync(listFile, 'utf8')) as QuarantineEntry[];
};

const testIds = (testInfo: TestInfo): string[] => [
  ...testInfo.annotations.filter((a) => a.type === 'id' && a.description).map((a) => a.description as string),
  ...(testInfo.title.match(/PMM-T\d+/g) ?? []),
  testInfo.title,
  `${path.relative(testInfo.config.rootDir, testInfo.file).split(path.sep).join('/')} › ${testInfo.title}`,
];

export const quarantineFor = (testInfo: TestInfo, today = new Date().toISOString().slice(0, 10)) => {
  const ids = testIds(testInfo);

  return entries().find((entry) => ids.includes(entry.test) && entry.until >= today);
};
