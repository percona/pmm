import type { Investigation, InvestigationStatus } from 'types/assistant.types';

export const Messages = {
  title: 'Investigations',
  empty:
    'No saved investigations yet. Under an answer in the chat, choose "Save as investigation" to keep what you found.',
  loading: 'Loading the investigations',
  failed: 'PMM could not load the investigations.',
  showAll: 'Show all',
  statuses: {
    open: 'Open',
    resolved: 'Resolved',
  } satisfies Record<InvestigationStatus, string>,
  columns: {
    title: 'Title',
    status: 'Status',
    services: 'Services',
    author: 'Author',
    updated: 'Updated',
  },
  savedBy: ({ author, drafted }: Pick<Investigation, 'author' | 'drafted'>) =>
    drafted
      ? `Drafted with PMM Assistant, saved by ${author}`
      : `Saved by ${author}`,
  save: 'Save as investigation',
  openSaved: 'Open the saved investigation',
  saved: 'Investigation saved',
  dialogTitle: 'Save as investigation',
  editTitle: 'Edit investigation',
  drafting:
    'PMM Assistant is writing a draft from this chat. You can already type.',
  draftReady: 'PMM Assistant wrote a draft. Check it before you save.',
  draftFailed: (reason: string) =>
    `There is no draft, so fill in the fields yourself. ${reason}`,
  draftUnreadable: 'The answer of the model was not in the expected form.',
  drafted: 'Drafted by the model',
  fields: {
    title: 'Title',
    summary: 'Summary',
    rootCause: 'Root cause',
    fix: 'Fix',
  },
  markdown: 'You can use Markdown.',
  titleRequired: 'Enter a title',
  tooLong: (max: number) =>
    `Use at most ${max.toLocaleString('en')} characters`,
  services: 'Services',
  evidence: 'Evidence',
  evidenceHelp:
    "Kept with the data that the chat showed. You can't change it after you save.",
  noEvidence: 'This chat has no charts or steps with data to keep.',
  share: 'Share with other PMM users',
  // The rule itself is in managed/models/assistant_investigation_helpers.go.
  shareHelp:
    "Users can read it if they have at least your role in PMM, and if Access Roles don't limit what they see, or limit it exactly as they limit you. PMM administrators can delete it.",
  // PMM Server answers with the same two texts when it refuses to share one.
  notShareable:
    "This chat holds data that you read with other permissions, so it can't be shared.",
  noSavedChat: 'Only an investigation from a saved chat can be shared.',
  cancel: 'Cancel',
  submit: 'Save',
  steps: 'Steps',
  dataAsOf: (time: string) => `Data as of ${time}`,
  unreadable: (count: number) =>
    count === 1
      ? "1 item comes from another version of PMM and can't be shown."
      : `${count} items come from another version of PMM and can't be shown.`,
};
