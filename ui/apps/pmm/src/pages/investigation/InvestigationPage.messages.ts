export const Messages = {
  title: 'Investigation',
  back: 'Investigations',
  loading: 'Loading the investigation',
  notFound: 'Investigation not found',
  notFoundReason: 'It was deleted, or its author does not share it with you.',
  failed: 'PMM could not load this investigation.',
  times: (created: string, updated: string) =>
    created === updated ? created : `${created}, updated ${updated}`,
  noText: 'Nothing written yet.',
  noEvidence: 'No evidence was saved.',
  evidenceNote:
    'As it was when the investigation was saved or updated from its chat. The links open the same data in PMM as it is now, with your permissions.',
  resolve: 'Mark as resolved',
  reopen: 'Reopen',
  edit: 'Edit',
  ticketLink:
    'The PMM users who may read this investigation can open the link in it.',
  privateTicketLink:
    'Only you can open the link in it, until you share the investigation.',
  addTicket: 'Link ticket',
  editTicket: 'Edit ticket',
  removeTicket: 'Remove ticket',
  ticketHelp:
    'Keep the ticket of this investigation here, as your ticket system shows it. Everyone who can read the investigation sees it.',
  ticketIdHelp: 'The number or name, such as INC0010023.',
  ticketRequired: 'Enter the ticket',
  ticketUrl: 'Address',
  ticketUrlHelp: 'Optional. PMM links the ticket to it.',
  ticketUrlInvalid:
    'Enter an http or https URL without a user name or a password',
  delete: 'Delete',
  deleteTitle: 'Delete investigation',
  deleteMessage: (title: string) => `Delete "${title}"? This can't be undone.`,
  deleteOfOtherMessage: (title: string, author: string) =>
    `Delete "${title}", which ${author} saved and shares? It goes away for ${author} too. This can't be undone.`,
  becamePrivate:
    'This investigation is private now. Your permissions changed since you saved it, so your new text can hold data that its readers may not see.',
  deleted: 'Investigation deleted',
  continueInChat: 'Continue in chat',
  ask: 'Ask about this',
  askPrompt: (title: string, summary: string) =>
    `Look at the saved investigation "${title}" and tell me whether this still happens.${summary && ` Its summary: "${summary}"`}`,
};
