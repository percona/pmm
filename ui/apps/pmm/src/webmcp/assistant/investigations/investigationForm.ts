import { z } from 'zod';
import { Messages } from './investigations.messages';

// What PMM Server takes.
export const MAX_TITLE = 200;
export const MAX_TEXT = 10_000;

const text = z.string().trim().max(MAX_TEXT, Messages.tooLong(MAX_TEXT));

export const investigationTextsSchema = z.object({
  title: z
    .string()
    .trim()
    .min(1, Messages.titleRequired)
    .max(MAX_TITLE, Messages.tooLong(MAX_TITLE)),
  summary: text,
  rootCause: text,
  fix: text,
});

export type InvestigationTexts = z.output<typeof investigationTextsSchema>;
