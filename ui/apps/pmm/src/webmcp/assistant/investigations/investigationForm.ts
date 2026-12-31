import { tz } from '@date-fns/tz';
import { format, isValid, parseISO } from 'date-fns';
import type { Investigation } from 'types/assistant.types';
import { z } from 'zod';
import { Messages } from './investigations.messages';

// What PMM Server takes.
export const MAX_TITLE = 200;
export const MAX_TEXT = 10_000;
export const MAX_REASON = 1000;
export const MAX_EVENTS = 30;
export const MAX_EVENT_TEXT = 500;

export const CONFIDENCES = ['none', 'low', 'medium', 'high'] as const;

const textUpTo = (max: number) =>
  z.string().trim().max(max, Messages.tooLong(max));

const eventSchema = z
  .object({
    // On the clock of the user's time zone, such as 2026-12-30T14:05.
    time: z.string(),
    text: z
      .string()
      .transform((text) => text.replace(/\s+/g, ' ').trim())
      .pipe(textUpTo(MAX_EVENT_TEXT)),
    // What the event was read with: it has the seconds, and tells apart an hour that a clock shows twice.
    instant: z.string().optional(),
  })
  .refine(({ time, text }) => !text || isValid(parseISO(time)), {
    path: ['time'],
    message: Messages.timeRequired,
  });

export const investigationSchema = z.object({
  title: z
    .string()
    .trim()
    .min(1, Messages.titleRequired)
    .max(MAX_TITLE, Messages.tooLong(MAX_TITLE)),
  summary: textUpTo(MAX_TEXT),
  timeline: z
    .array(eventSchema)
    // An event without text was never filled in, or is emptied to remove it.
    .transform((events) => events.filter(({ text }) => text)),
  rootCause: textUpTo(MAX_TEXT),
  confidence: z.enum(CONFIDENCES),
  confidenceReason: textUpTo(MAX_REASON),
  fix: textUpTo(MAX_TEXT),
});

export type InvestigationValues = z.output<typeof investigationSchema>;
type EventValues = InvestigationValues['timeline'][number];

// What an author writes, or the model for them.
export type InvestigationContent = Pick<
  Investigation,
  | 'title'
  | 'summary'
  | 'timeline'
  | 'rootCause'
  | 'confidence'
  | 'confidenceReason'
  | 'fix'
>;

export const EMPTY_VALUES: InvestigationValues = {
  title: '',
  summary: '',
  timeline: [],
  rootCause: '',
  confidence: 'none',
  confidenceReason: '',
  fix: '',
};

export const toClock = (time: string | Date, timezone: string) =>
  format(time, "yyyy-MM-dd'T'HH:mm", { in: tz(timezone) });

export const toValues = (
  {
    title,
    summary,
    timeline,
    rootCause,
    confidence,
    confidenceReason,
    fix,
  }: InvestigationContent,
  timezone: string
): InvestigationValues => ({
  title,
  summary,
  timeline: timeline.map(({ time, text }) => ({
    time: toClock(time, timezone),
    text,
    instant: time,
  })),
  rootCause,
  confidence: confidence || 'none',
  confidenceReason,
  fix,
});

const toInstant = ({ time, instant }: EventValues, timezone: string) =>
  instant && toClock(instant, timezone) === time
    ? instant
    : new Date(Number(parseISO(time, { in: tz(timezone) }))).toISOString();

export const toContent = (
  {
    title,
    summary,
    timeline,
    rootCause,
    confidence,
    confidenceReason,
    fix,
  }: InvestigationValues,
  timezone: string
): InvestigationContent => ({
  title,
  summary,
  timeline: timeline.map((event) => ({
    time: toInstant(event, timezone),
    text: event.text,
  })),
  rootCause,
  confidence: confidence === 'none' ? '' : confidence,
  confidenceReason: confidence === 'none' ? '' : confidenceReason,
  fix,
});

// Only what differs from the saved values, so that nothing changed elsewhere in the meantime is taken back.
export const toChanges = (
  values: InvestigationValues,
  saved: InvestigationValues,
  timezone: string
): Partial<InvestigationContent> => {
  const before = new Map(Object.entries(toContent(saved, timezone)));
  return Object.fromEntries(
    Object.entries(toContent(values, timezone)).filter(
      ([name, value]) =>
        JSON.stringify(value) !== JSON.stringify(before.get(name))
    )
  );
};

type Value = InvestigationValues[keyof InvestigationValues];

// Whether two values of a field look the same to the user.
export const isSame = (a: Value, b: Value) => {
  const shown = (value: Value) =>
    typeof value === 'string'
      ? value
      : JSON.stringify(value.map(({ time, text }) => [time, text]));
  return shown(a) === shown(b);
};
