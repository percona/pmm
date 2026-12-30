export const Messages = {
  title: 'Pages',
  empty:
    'No pages yet. To get one, turn on "Answer as a page" when you ask, or choose "Open as page" under an answer in the chat.',
  kept: 'PMM deletes a page 90 days after its last change, unless it is pinned or has a link.',
  loading: 'Loading your pages',
  failed: 'PMM could not load your pages.',
  changed: (time: string) => `Changed ${time}`,
  pinned: 'Pinned',
  delete: (title: string) => `Delete ${title}`,
  showAll: (count: number) => `Show all ${count}`,
  showLess: 'Show less',
  deleteTitle: 'Delete page',
  deleteMessage: (title: string) =>
    `Delete "${title}"? Its pin goes too, and its links stop working. This can't be undone.`,
  confirm: 'Delete page',
};
