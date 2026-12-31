export const Messages = {
  title: 'PMM Assistant',
  you: 'You',
  subtitle: 'Uses the PMM tools of this tab',
  open: 'Open PMM Assistant',
  close: 'Close',
  settings: 'Assistant settings',
  newChat: 'New chat',
  stop: 'Stop this answer',
  history: 'History',
  name: 'Name',
  save: 'Save',
  cancel: 'Cancel',
  retry: 'Try again',
  cantShow: 'PMM could not show this item.',
  dataNotice:
    "Your questions, and the PMM data needed to answer them, go to your organization's model provider.",
  noTools: 'PMM tools are not available in this page. Turn on MCP in Settings.',
  sessionEnded: 'Your PMM session has ended. Reload the page to sign in again.',
  unreachable:
    'Could not reach PMM Server. Check your connection and try again.',
  serverError: (status: number) =>
    `PMM Server answered with an error (HTTP ${status}). Try again.`,
  streamError: (message: string) => `Model provider error: ${message}`,
  refused: 'The provider filtered this answer.',
  maxTokens: 'The answer hit the length limit and was cut off.',
  tooManySteps: (steps: number) =>
    `Stopped after ${steps} tool calls. Ask again to continue.`,
  askedNext: (prompt: string) => `Next: ${prompt}`,
  askAbout: {
    query: 'Ask about this query',
    alert: 'Investigate this alert',
    page: 'Ask about this page',
  },
  explainQuery: (queryid: string, service?: string) =>
    `Explain the query ${queryid} ${service ? `on ${service}` : 'selected in Query Analytics'}: what it does, why it is slow and how to fix it.`,
  investigateRule: (ruleUid: string) =>
    `Investigate the alert rule on this page (UID ${ruleUid}): which of its alerts fire and since when, their likely cause with data from before and after they started, and the fix.`,
  explainPage:
    'What does this page show now, and does anything on it need attention?',
  startersTitle: 'Ask PMM',
  starters: {
    query: [
      'Show the execution plan of this query and what it means.',
      'Would an index help this query?',
      'How did this query change over this time range?',
    ],
    qan: [
      'Which queries take the most time here, and why?',
      'Which queries ran most often in this time range?',
      'Which queries examine many more rows than they return?',
    ],
    dashboard: [
      'What stands out on this dashboard?',
      'Which queries took the most time in this time range?',
      'How does this compare with the same time yesterday?',
    ],
    alert: [
      'Is this alert firing, and since when?',
      'What else is wrong on the same service?',
      'Is anything else alerting right now?',
    ],
    assistant_page: [
      'Are the texts on this page still true?',
      'Add the top queries by load to this page.',
      'What is missing on this page?',
    ],
    pmm: [
      'How are my databases doing?',
      'Which queries took the most time in the last hour?',
      'Is anything alerting right now?',
    ],
  },
};
