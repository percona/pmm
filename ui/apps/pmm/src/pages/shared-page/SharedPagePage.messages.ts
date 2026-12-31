export const Messages = {
  title: 'Shared page',
  loading: 'Loading the page',
  notFound: 'Page not found',
  notFoundReason: 'Its link was deleted.',
  failed: 'PMM could not load this page.',
  sharedBy: (author: string, time: string) =>
    `Shared by ${author}, ${time}. It shows that time, with the data that you may read.`,
  sharedByYou: (time: string) =>
    `Shared by you, ${time}. Others see that time too, with the data that they may read.`,
  textsHidden:
    'The texts of this page are left out, because its author may read more than you.',
  noData: 'Some blocks have no data that you may read.',
  empty: 'Nothing on this page that you may read',
  copy: 'Save a copy',
  copied: 'Saved as a page of yours',
  until: (range: string, time: string) => `${range}, until ${time}`,
  author: (author: string) => `Shared by ${author}`,
  ticketLink: 'Anyone who can sign in to this PMM can open the link in it.',
};
