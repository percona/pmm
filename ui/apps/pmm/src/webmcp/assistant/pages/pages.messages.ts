import type { PageRange } from './pageContent';

export const Messages = {
  page: 'Page',
  open: 'Open the page',
  untitled: 'Answer',
  openAsPage: 'Open as page',
  // An answer with more blocks and texts than a page takes.
  firstBlocks: (count: number) => `The page has the first ${count} parts.`,
  changed: 'Page changed',
  undo: 'Undo',
  changedMeanwhile:
    'This page changed in the meantime. You see it as it is now: make your change again.',
  notSaved: (reason: string) => `PMM could not save the page: ${reason}`,
  blocks: 'Blocks of the page',
  ranges: {
    '15m': 'Last 15 minutes',
    '1h': 'Last hour',
    '6h': 'Last 6 hours',
    '24h': 'Last 24 hours',
    '7d': 'Last 7 days',
  } satisfies Record<PageRange, string>,
  text: 'Text',
  written: (time: string) => `Written ${time}`,
  loadingBlock: (title: string) => `Loading ${title}`,
  noData: 'No data in this period.',
  blockFailed: (reason: string) => `PMM could not load this: ${reason}`,
  fixedPeriod: 'Fixed period: it does not move with time.',
  ownPeriod: "Its own period: it does not follow the page's.",
  alwaysNow: 'Always shows what needs attention now.',
  otherVersion:
    "This page comes from another version of PMM and can't be shown.",
  deleteLink: 'Delete link',
  deleteLinkTitle: 'Delete link',
  deleteLinkMessage:
    "Delete this link? It stops working for everyone who has it. This can't be undone.",
  linkDeleted: 'Link deleted',
};
