import { timeBeforeNow } from '../blocks/parseBlock';
import {
  isPageText,
  PAGE_RANGES,
  type PageBlock,
  type PageContent,
  type PageRange,
  type PageText,
} from './pageContent';

export type PageItem = PageContent['blocks'][number];

// What PMM Server takes.
export const MAX_PAGE_TITLE = 80;
const MAX_NAME = 40;

export const rangeMs = (range: PageRange) => timeBeforeNow(`now-${range}`) ?? 0;

// The length of a period that ends now, or undefined for a block that follows its page or has a fixed end.
export const livePeriodMs = ({
  period_from,
  period_to = 'now',
}: Record<string, unknown>) =>
  /^\s*now\s*$/i.test(String(period_to))
    ? timeBeforeNow(String(period_from))
    : undefined;

export const hasOwnPeriod = ({ period_from, period_to }: PageBlock) =>
  period_from !== undefined || period_to !== undefined;

// Leaves out a period that the page's range already gives, so that the block follows the page when its range changes.
export const withoutPageRange = (
  fields: Record<string, unknown>,
  range: PageRange
) => {
  const { period_from: _, period_to: __, ...rest } = fields;
  // Problems are always those of now.
  return fields.type === 'problems' || livePeriodMs(fields) === rangeMs(range)
    ? rest
    : fields;
};

// The first of b1, b2 and so on that the page doesn't have.
export const newBlockId = (taken: Set<string>) => {
  let number = 1;
  while (taken.has(`b${number}`)) {
    number += 1;
  }
  return `b${number}`;
};

// What a menu calls a block.
export const itemName = (item: PageItem) => {
  if (!isPageText(item)) {
    return String(item.title ?? item.type);
  }
  const text = item.text.replace(/[#*`_>[\]]/g, '').trim();
  const [line] = text.split('\n');
  return line.length > MAX_NAME || line !== text
    ? `${line.slice(0, MAX_NAME).trimEnd()}…`
    : line;
};

const changeItem = (
  content: PageContent,
  id: string,
  change: (item: PageItem) => PageItem
): PageContent => ({
  ...content,
  blocks: content.blocks.map((item) => (item.id === id ? change(item) : item)),
});

export const moveItem = (
  content: PageContent,
  id: string,
  by: 1 | -1
): PageContent => {
  const blocks = [...content.blocks];
  const from = blocks.findIndex((item) => item.id === id);
  const [item] = blocks.splice(from, 1);
  blocks.splice(from + by, 0, item);
  return { ...content, blocks };
};

export const removeItem = (content: PageContent, id: string): PageContent => ({
  ...content,
  blocks: content.blocks.filter((item) => item.id !== id),
});

export const toggleWidth = (content: PageContent, id: string) =>
  changeItem(content, id, (item) => {
    const { width, ...full } = item;
    return (width ? full : { ...full, width: 'half' }) as PageItem;
  });

export const newText = (
  { id, width }: Pick<PageItem, 'id' | 'width'>,
  text: string,
  writtenAt: string
): PageText => ({
  id,
  ...(width && { width }),
  type: 'text',
  text,
  written_at: writtenAt,
});

export const changeText = (content: PageContent, id: string, text: string) =>
  changeItem(content, id, (item) =>
    newText(item, text, new Date().toISOString())
  );

// The shortest range that covers a period.
export const coveringRange = (periodMs: number): PageRange =>
  PAGE_RANGES.find((range) => rangeMs(range) >= periodMs) ??
  PAGE_RANGES[PAGE_RANGES.length - 1];
