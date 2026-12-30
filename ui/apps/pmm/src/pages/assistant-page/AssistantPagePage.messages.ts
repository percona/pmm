import type { PageRange } from 'webmcp/assistant/pages/pageContent';

export const Messages = {
  title: 'Page',
  back: 'PMM Assistant',
  loading: 'Loading the page',
  notFound: 'Page not found',
  notFoundReason: 'It was deleted, or it belongs to another user.',
  failed: 'PMM could not load this page.',
  range: 'Time range',
  ranges: {
    '15m': 'Last 15 minutes',
    '1h': 'Last hour',
    '6h': 'Last 6 hours',
    '24h': 'Last 24 hours',
    '7d': 'Last 7 days',
  } satisfies Record<PageRange, string>,
  refresh: 'Refresh',
  pin: 'Pin to Home',
  unpin: 'Unpin',
  share: 'Share',
  askForChange: 'Ask for a change',
  more: 'More actions',
  rename: 'Rename',
  renameTitle: 'Rename page',
  delete: 'Delete',
  deleteTitle: 'Delete page',
  deleteMessage: (title: string) =>
    `Delete "${title}"? Its links stop working. This can't be undone.`,
  deleted: 'Page deleted',
  keptFor:
    'PMM deletes this page after 90 days without a change, unless you pin it or make a link.',
  empty: 'Nothing on this page',
  emptyReason: 'Ask the assistant to add something.',
  actions: (name: string) => `Actions for ${name}`,
  editText: 'Edit text',
  textLabel: 'Text, in Markdown',
  textChanged:
    'This text changed or was removed in the meantime, so yours is not saved. Copy yours, then open the text again.',
  moveUp: 'Move up',
  moveDown: 'Move down',
  halfWidth: 'Half width',
  fullWidth: 'Full width',
  remove: 'Remove',
  cancel: 'Cancel',
  save: 'Save',
  shareTitle: 'Share page',
  shareReaders:
    'Anyone who can sign in to this PMM and has the link can open it. They see the title, and the names and queries of the blocks. Of the data, they see only what they may read themselves.',
  shareTexts:
    'The texts show only to people who may read at least as much as you.',
  shareNoTexts:
    "The texts of this page do not show to anyone else, because PMM can't tell who may read them.",
  shareFrozen:
    'A link keeps the page as it is when you make the link, with the period that ends then. Later changes to the page do not show.',
  makeLink: 'Make a link',
  linkMade: 'Link made',
  links: 'Links of this page',
  linksFailed: 'PMM could not load the links of this page.',
  loadingLinks: 'Loading the links',
  made: (time: string) => `Made ${time}`,
  copyLink: (time: string) => `Copy the link made ${time}`,
  deleteLink: (time: string) => `Delete the link made ${time}`,
};
