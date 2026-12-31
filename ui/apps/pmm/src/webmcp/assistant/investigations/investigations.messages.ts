import type {
  Confidence,
  Investigation,
  InvestigationStatus,
} from 'types/assistant.types';

const CONFIDENCE: Record<Exclude<Confidence, ''>, string> = {
  low: 'Low',
  medium: 'Medium',
  high: 'High',
};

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
    ticket: 'Ticket',
    author: 'Author',
    updated: 'Updated',
  },
  savedBy: ({ author, drafted }: Pick<Investigation, 'author' | 'drafted'>) =>
    drafted
      ? `Drafted with PMM Assistant, saved by ${author}`
      : `Saved by ${author}`,
  save: 'Save as investigation',
  saveNew: 'Save as a new one',
  update: 'Update investigation',
  chooseUpdate: 'Investigation to update',
  openSaved: 'Open the saved investigation',
  updateHint: 'Ask more here, then update it with the new answers.',
  saved: 'Investigation saved',
  updated: 'Investigation updated',
  dialogTitle: 'Save as investigation',
  updateTitle: 'Update investigation',
  editTitle: 'Edit investigation',
  drafting:
    'PMM Assistant is writing a draft from this chat. You can already type.',
  draftReady: 'PMM Assistant wrote a draft. Check it before you save.',
  draftFailed: (reason: string) =>
    `There is no draft, so fill in the fields yourself. ${reason}`,
  draftUnreadable: 'The answer of the model was not in the expected form.',
  drafted: 'Drafted by the model',
  updateDrafting:
    'PMM Assistant is reading the newer answers. The fields have the saved texts, and you can already type.',
  updateReady:
    'PMM Assistant proposes these changes. Where a field differs, you see what is saved now. Check it before you save.',
  updateUnchanged:
    'PMM Assistant found nothing in the newer answers to change in the texts. You can change them yourself, and choose new evidence.',
  updateFailed: (reason: string) =>
    `There is no proposal, so change the texts yourself. ${reason}`,
  updateLoading: 'Loading the investigation',
  updateLoadFailed: 'PMM could not load the investigation to update.',
  updateShared:
    'Other users can read this investigation, and they will see the update. If the chat holds data that you read with other permissions than before, PMM stops sharing it.',
  updateEndedSharing:
    "This investigation is private now, and you can't share it again. Its chat holds data that you read with other permissions than before, so its readers may not see all of it.",
  savedNow: 'Saved now',
  savedNowOf: (field: string) => `Saved now: ${field}`,
  keepSaved: 'Keep what is saved',
  keepSavedOf: (field: string) => `Keep what is saved: ${field}`,
  nothingSaved: 'Empty',
  fields: {
    title: 'Title',
    summary: 'Summary',
    timeline: 'Timeline',
    rootCause: 'Root cause',
    confidence: 'Confidence in the root cause',
    confidenceReason: 'Reason for the confidence',
    fix: 'Fix',
  },
  confidences: { none: 'Not set', ...CONFIDENCE },
  confidence: (confidence: Exclude<Confidence, ''>) =>
    `Confidence: ${CONFIDENCE[confidence]}`,
  timelineHelp: (timezone: string) =>
    `What happened during the problem. The times are in the time zone ${timezone}.`,
  event: 'Event',
  eventOf: (number: number) => `Event ${number}`,
  eventTime: 'Time',
  eventTimeOf: (number: number) => `Time of event ${number}`,
  addEvent: 'Add an event',
  removeEvent: (number: number) => `Remove event ${number}`,
  timeRequired: 'Enter a date and a time',
  markdown: 'You can use Markdown.',
  titleRequired: 'Enter a title',
  tooLong: (max: number) =>
    `Use at most ${max.toLocaleString('en')} characters`,
  services: 'Services',
  ticket: 'Ticket',
  evidence: 'Evidence',
  evidenceHelp:
    'Kept with the data that the chat showed. After newer answers in the chat, you can choose again.',
  updateEvidenceHelp:
    'What you left out before is not selected. What is selected when you save replaces the saved evidence.',
  noEvidence: 'This chat has no charts or steps with data to keep.',
  loadingEvidence: 'Loading the charts of the page',
  missingEvidence: (count: number) =>
    count === 1
      ? "1 chart of a page could not be loaded, so you can't keep it."
      : `${count} charts of a page could not be loaded, so you can't keep them.`,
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
  similar: 'Similar investigations',
  unreadable: (count: number) =>
    count === 1
      ? "1 item comes from another version of PMM and can't be shown."
      : `${count} items come from another version of PMM and can't be shown.`,
};
