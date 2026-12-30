import { z } from 'zod';
import en from 'zod/v4/locales/en.js';

const MINUTE_MS = 60_000;
export const DAY_MS = 24 * 60 * MINUTE_MS;
const DEFAULT_PERIOD_MS = 60 * MINUTE_MS;
export const MAX_PERIOD_DAYS = 7;
const UNIT_MS = { s: 1000, m: MINUTE_MS, h: 60 * MINUTE_MS, d: DAY_MS };

const MAX_TITLE = 80;
const MAX_EXPR = 2000;
const MAX_QUERIES = 4;
export const MAX_ROWS = 10;
// Rows with text take several lines in the narrow panel.
const DEFAULT_TEXT_ROWS = 5;

const TYPES = [
  'timeseries',
  'stat',
  'bars',
  'top_queries',
  'query',
  'problems',
] as const;
export const UNITS = [
  's',
  'ms',
  'percent',
  'percentunit',
  'bytes',
  'short',
  'ops',
] as const;
export const ORDERS = ['load', 'latency', 'count'] as const;

// One flat object: providers refuse a union at the top level of a tool's parameters.
export const BLOCK_INPUT_SCHEMA = {
  type: 'object',
  properties: {
    type: { type: 'string', enum: TYPES, description: 'What to draw.' },
    title: {
      type: 'string',
      description: `What the block shows, in the user's language: 1 to ${MAX_TITLE} characters.`,
    },
    queries: {
      type: 'array',
      minItems: 1,
      maxItems: MAX_QUERIES,
      description: `Type timeseries: 1 to ${MAX_QUERIES} MetricsQL queries on one axis, so in the same unit.`,
      items: {
        type: 'object',
        properties: {
          expr: { type: 'string', description: 'MetricsQL expression.' },
          legend: {
            type: 'string',
            description:
              'Name of its series; can use labels, such as {{service_name}}.',
          },
        },
        required: ['expr'],
      },
    },
    threshold: {
      type: 'object',
      description:
        'Type timeseries, optional: a reference line, with a value or an expr that returns one series.',
      properties: {
        value: { type: 'number' },
        expr: { type: 'string' },
        label: { type: 'string', description: 'Name of the line.' },
      },
      required: ['label'],
    },
    query: {
      type: 'string',
      description:
        'Types stat and bars: one MetricsQL expression, read at the end of the period. For stat it must return one series.',
    },
    unit: {
      type: 'string',
      enum: UNITS,
      description:
        'Types timeseries, stat and bars: unit of the values. percentunit is a share from 0 to 1.',
    },
    label_name: {
      type: 'string',
      description: 'Type bars: the label that names each bar.',
    },
    service_name: {
      type: 'string',
      description:
        'Types top_queries and query: service name from pmm_inventory. Type problems, optional: keep the problems of this service.',
    },
    order_by: {
      type: 'string',
      enum: ORDERS,
      description: 'Type top_queries: load by default.',
    },
    limit: {
      type: 'integer',
      minimum: 1,
      maximum: MAX_ROWS,
      description: `Types bars (${MAX_ROWS} by default), top_queries and problems (${DEFAULT_TEXT_ROWS}): rows to show.`,
    },
    queryid: {
      type: 'string',
      description: 'Type query: query ID from pmm_top_queries.',
    },
    period_from: {
      type: 'string',
      description: `Start: RFC3339 or relative such as now-6h; default 1 h before period_to, at most ${MAX_PERIOD_DAYS} days.`,
    },
    period_to: {
      type: 'string',
      description: 'End: RFC3339 or relative; default now.',
    },
  },
  required: ['type', 'title'],
};

const text = (max: number) => z.string().trim().min(1).max(max);
const expr = text(MAX_EXPR);
const unit = z.enum(UNITS).optional();
const limit = z.int().min(1).max(MAX_ROWS);
const title = text(MAX_TITLE);
const serviceName = text(200);

export const blockSchema = z.discriminatedUnion(
  'type',
  [
    z.strictObject({
      type: z.literal('timeseries'),
      title,
      queries: z
        .array(
          z.strictObject({
            expr,
            legend: z.string().trim().max(MAX_TITLE).optional(),
          })
        )
        .min(1)
        .max(MAX_QUERIES),
      unit,
      threshold: z
        .strictObject({
          value: z.number().optional(),
          expr: expr.optional(),
          label: text(MAX_TITLE),
        })
        .refine((t) => (t.value === undefined) !== (t.expr === undefined), {
          error: 'needs either value or expr',
        })
        .optional(),
    }),
    z.strictObject({ type: z.literal('stat'), title, query: expr, unit }),
    z
      .strictObject({
        type: z.literal('bars'),
        title,
        query: expr,
        unit,
        label_name: z.string().regex(/^[a-zA-Z_][a-zA-Z0-9_]*$/),
        limit: limit.default(MAX_ROWS),
      })
      .transform(({ label_name, ...block }) => ({
        ...block,
        labelName: label_name,
      })),
    z
      .strictObject({
        type: z.literal('top_queries'),
        title,
        service_name: serviceName,
        order_by: z.enum(ORDERS).default('load'),
        limit: limit.default(DEFAULT_TEXT_ROWS),
      })
      .transform(({ service_name, order_by, ...block }) => ({
        ...block,
        serviceName: service_name,
        orderBy: order_by,
      })),
    z
      .strictObject({
        type: z.literal('query'),
        title,
        service_name: serviceName,
        queryid: z.string().regex(/^[0-9A-Za-z_-]{1,64}$/),
      })
      .transform(({ service_name, ...block }) => ({
        ...block,
        serviceName: service_name,
      })),
    z
      .strictObject({
        type: z.literal('problems'),
        title,
        service_name: serviceName.optional(),
        limit: limit.default(DEFAULT_TEXT_ROWS),
      })
      .transform(({ service_name, ...block }) => ({
        ...block,
        serviceName: service_name,
      })),
  ],
  { error: `must be one of ${TYPES.join(', ')}` }
);

// The bundler drops zod's default messages, which leaves only 'Invalid input'.
const { localeError } = en();

const RELATIVE_TIME = /^now\s*-\s*(\d+)\s*([smhd])$/i;
const RFC3339 =
  /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/i;

// The same expressions as the period_from and period_to of PMM's /mcp tools.
const parseTime = (name: string, value: unknown, now: number) => {
  const expression = String(value).trim();
  if (/^now$/i.test(expression)) {
    return now;
  }
  const relative = RELATIVE_TIME.exec(expression);
  if (relative) {
    const unitMs = UNIT_MS[relative[2].toLowerCase() as keyof typeof UNIT_MS];
    return now - Number(relative[1]) * unitMs;
  }
  const time = RFC3339.test(expression) ? Date.parse(expression) : NaN;
  if (Number.isNaN(time)) {
    throw new Error(
      `${name}: invalid time '${expression.slice(0, 40)}': use RFC3339 (2026-09-14T10:00:00Z) or a relative expression such as now-1h`
    );
  }
  return time;
};

export interface Period {
  from: Date;
  to: Date;
}

const parsePeriod = (from: unknown, to: unknown, now: Date): Period => {
  const end = Math.min(
    to === undefined
      ? now.getTime()
      : parseTime('period_to', to, now.getTime()),
    now.getTime()
  );
  const start =
    from === undefined
      ? end - DEFAULT_PERIOD_MS
      : parseTime('period_from', from, now.getTime());
  if (start >= end) {
    throw new Error('period_from must be before period_to and before now');
  }
  if (end - start > MAX_PERIOD_DAYS * DAY_MS) {
    throw new Error(`the period can be at most ${MAX_PERIOD_DAYS} days`);
  }
  return { from: wholeSecond(start), to: wholeSecond(end) };
};

const wholeSecond = (time: number) => new Date(Math.floor(time / 1000) * 1000);

const isParameter = (
  name: PropertyKey
): name is keyof typeof BLOCK_INPUT_SCHEMA.properties =>
  name !== 'type' && name in BLOCK_INPUT_SCHEMA.properties;

// Checks the model's input; the errors tell the model what to change.
export const parseBlock = (input: object, now: Date) => {
  const { period_from, period_to, ...fields } = Object.fromEntries(
    // Models send null or an empty string for a parameter they leave out.
    Object.entries(input).filter(([, value]) => value !== null && value !== '')
  );
  const result = blockSchema.safeParse(fields, { error: localeError });
  if (!result.success) {
    throw new Error(
      result.error.issues
        .map(({ path, message }) => {
          const [name] = path;
          if (path.length === 1 && isParameter(name) && !(name in fields)) {
            return `${name} is missing, add it. ${BLOCK_INPUT_SCHEMA.properties[name].description}`;
          }
          return path.length > 0 ? `${path.join('.')}: ${message}` : message;
        })
        .join('; ')
    );
  }
  return {
    block: result.data,
    period: parsePeriod(period_from, period_to, now),
  };
};
