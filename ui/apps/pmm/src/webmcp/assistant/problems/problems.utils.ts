import type { Problem, SkippedSource } from 'types/problems.types';
import { alertPrompt } from './alerts.utils';
import { Messages } from './problems.messages';
import { describePlace, quote } from './prompts.utils';

// The question that the Ask button of a problem sends.
export const problemPrompt = ({
  source,
  what,
  serviceName,
  nodeName,
  since,
  queryid,
}: Problem) => {
  const place = describePlace({ serviceName, nodeName });
  switch (source) {
    case 'query':
      return `Why did the query ${queryid}${place} get slower in the last 15 minutes, and how do I fix it?`;
    case 'alert':
      return alertPrompt({
        name: what,
        state: 'Alerting',
        serviceName,
        nodeName,
        since,
      });
    case 'advisor':
      return `Explain the failed Advisor check ${quote(what)}${place}: what it means and how to fix it.`;
    default:
      return `Look into the problem ${quote(what)}${place}: why it happens and how to fix it.`;
  }
};

export const describeSkipped = (skipped: SkippedSource[]) =>
  Messages.notChecked(
    skipped.map(
      ({ source, reason }) =>
        `${Messages.skippedSources[source] ?? source} (${reason})`
    )
  );
