import { z } from 'zod';
import type { BlockSnapshot } from './blocks.types';
import { DAY_MS, MAX_PERIOD_DAYS, ORDERS, UNITS } from './parseBlock';

// Above what a block has, and few enough for another user's block to draw at once.
const MAX_SPAN_MS = (MAX_PERIOD_DAYS + 1) * DAY_MS;
const MAX_POINTS = 500;
const MAX_SERIES = 10;
const MAX_ITEMS = 50;

const time = z.iso.datetime({ offset: true });
const points = z.array(z.tuple([z.number(), z.number()])).max(MAX_POINTS);
const step = z.number().positive();
const unit = z.enum(UNITS).optional();
const queryNumbers = {
  fingerprint: z.string(),
  load: z.number(),
  count: z.number(),
  latency: z.number(),
};
const problemSource = z.enum(['alert', 'health', 'advisor', 'query']);

const common = {
  title: z.string(),
  from: time,
  to: time,
  fetchedAt: time,
};

const snapshotSchema: z.ZodType<BlockSnapshot> = z.discriminatedUnion('type', [
  z.object({
    type: z.literal('timeseries'),
    ...common,
    unit,
    queries: z
      .array(z.object({ expr: z.string(), legend: z.string().optional() }))
      .max(MAX_ITEMS),
    threshold: z
      .object({
        value: z.number().optional(),
        expr: z.string().optional(),
        label: z.string(),
      })
      .optional(),
    data: z.object({
      series: z
        .array(z.object({ name: z.string(), points: points.nonempty() }))
        .max(MAX_SERIES),
      leftOut: z.number(),
      step,
      threshold: z.object({ value: z.number(), label: z.string() }).optional(),
    }),
  }),
  z.object({
    type: z.literal('stat'),
    ...common,
    unit,
    query: z.string(),
    data: z.object({ value: z.number(), points, step }),
  }),
  z.object({
    type: z.literal('bars'),
    ...common,
    unit,
    query: z.string(),
    labelName: z.string(),
    limit: z.number(),
    data: z.object({
      bars: z
        .array(z.object({ label: z.string(), value: z.number() }))
        .max(MAX_ITEMS),
      leftOut: z.number(),
    }),
  }),
  z.object({
    type: z.literal('top_queries'),
    ...common,
    serviceName: z.string(),
    orderBy: z.enum(ORDERS),
    limit: z.number(),
    data: z.object({
      queries: z
        .array(z.object({ queryid: z.string(), ...queryNumbers }))
        .max(MAX_ITEMS),
      total: z.number(),
    }),
  }),
  z.object({
    type: z.literal('query'),
    ...common,
    serviceName: z.string(),
    queryid: z.string(),
    data: z.object({
      ...queryNumbers,
      rowsExamined: z.number().optional(),
      rowsSent: z.number().optional(),
    }),
  }),
  z
    .object({
      type: z.literal('problems'),
      ...common,
      serviceName: z.string().optional(),
      limit: z.number(),
      data: z.object({
        problems: z
          .array(
            z.object({
              severity: z.enum(['critical', 'error', 'warning', 'notice']),
              source: problemSource,
              what: z.string(),
              serviceName: z.string().optional(),
              nodeName: z.string().optional(),
              since: time.optional(),
              queryid: z.string().optional(),
              pmmUrl: z.string().optional(),
            })
          )
          .max(MAX_ITEMS),
        total: z.number(),
        skipped: z
          .array(z.object({ source: problemSource, reason: z.string() }))
          .max(MAX_ITEMS),
      }),
    })
    // The key is there without a service too, as in a new block.
    .transform(({ serviceName, ...block }) => ({ ...block, serviceName })),
]);

// A block saved with a chat, or undefined when it can't be drawn, such as one of another PMM version.
export const parseSnapshot = (value: unknown): BlockSnapshot | undefined => {
  const { data } = snapshotSchema.safeParse(value);
  const span = data && Date.parse(data.to) - Date.parse(data.from);
  return span !== undefined && span >= 0 && span <= MAX_SPAN_MS
    ? data
    : undefined;
};
