import { z } from 'zod';

export const MAX_PAGE_BLOCKS = 12;
export const MAX_PAGE_TEXT = 4000;
export const PAGE_RANGES = ['15m', '1h', '6h', '24h', '7d'] as const;
export type PageRange = (typeof PAGE_RANGES)[number];
export const DEFAULT_PAGE_RANGE: PageRange = '1h';

const item = {
  id: z.string().regex(/^[a-z0-9][a-z0-9_-]{0,31}$/),
  // A whole row by default.
  width: z.literal('half').optional(),
};

const pageTextSchema = z.object({
  ...item,
  type: z.literal('text'),
  // Markdown.
  text: z.string().min(1).max(MAX_PAGE_TEXT),
  // RFC 3339: the numbers in a text don't follow the data.
  written_at: z.string(),
});

// The input of pmm_ui_show_block, which parseBlock checks when its data loads. Without a period of its own, it follows the
// page's range.
const pageBlockSchema = z.looseObject({
  ...item,
  type: z.string().refine((type) => type !== 'text'),
});

const pageContentSchema = z.object({
  // The page shows the last time of this length.
  range: z.enum(PAGE_RANGES),
  blocks: z
    .array(z.union([pageTextSchema, pageBlockSchema]))
    .max(MAX_PAGE_BLOCKS),
});

export type PageText = z.output<typeof pageTextSchema>;
export type PageBlock = z.output<typeof pageBlockSchema>;
export type PageContent = z.output<typeof pageContentSchema>;

export const isPageText = (block: PageText | PageBlock): block is PageText =>
  block.type === 'text';

// Reads the content of a page from PMM Server; throws when this version of PMM doesn't know it.
export const parsePageContent = (json: string): PageContent =>
  pageContentSchema.parse(JSON.parse(json));

// What parseBlock takes to load a block of a page over the range.
export const toLoadInput = (
  { id: _, width: __, ...input }: PageBlock,
  range: PageRange
): Record<string, unknown> =>
  input.period_from === undefined && input.period_to === undefined
    ? { ...input, period_from: `now-${range}` }
    : input;
