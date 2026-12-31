import type { ProblemSeverity, ProblemSource } from 'types/problems.types';

export const Messages = {
  title: 'Needs attention',
  titleWithCount: (count: number) => `Needs attention (${count})`,
  empty: 'Nothing needs attention',
  failed: 'PMM could not check what needs attention.',
  loading: 'Checking what needs attention',
  updated: (time: string) => `Updated ${time}`,
  refresh: (time: string) => `Refresh. Updated ${time}`,
  showAll: (count: number) => `Show all ${count}`,
  showLess: 'Show less',
  listed: (shown: number, total: number) =>
    `Showing the first ${shown} of ${total}.`,
  notChecked: (parts: string[]) => `Not checked: ${parts.join('; ')}.`,
  ask: 'Ask',
  askAbout: (what: string) => `Ask about: ${what}`,
  investigate: 'Investigate',
  investigateAlert: (what: string) => `Investigate: ${what}`,
  open: (what: string) => `Open in PMM: ${what}`,
  since: (time: string) => `since ${time}`,
  severities: {
    critical: 'Critical',
    error: 'Error',
    warning: 'Warning',
    notice: 'Notice',
  } satisfies Record<ProblemSeverity, string>,
  sources: {
    alert: 'Alert',
    health: 'Health check',
    advisor: 'Advisor',
    query: 'Query Analytics',
  } satisfies Record<ProblemSource, string>,
  skippedSources: {
    alert: 'alerts',
    health: 'health checks',
    advisor: 'Advisors',
    query: 'Query Analytics',
  } satisfies Record<ProblemSource, string>,
};
