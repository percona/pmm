import type { Problem, SkippedSource } from 'types/problems.types';
import { Messages } from './problems.messages';

// The text comes from alert rules and databases: on one line and inside quotes, it reads as the name that it is.
const quote = (text: string) => `"${text.replace(/["\s]+/g, ' ').trim()}"`;

// The question that the Ask button of a problem sends.
export const problemPrompt = ({
  source,
  what,
  serviceName,
  nodeName,
  queryid,
}: Problem) => {
  const place = serviceName
    ? ` on the service ${quote(serviceName)}`
    : nodeName
      ? ` on the node ${quote(nodeName)}`
      : '';
  switch (source) {
    case 'query':
      return `Why did the query ${queryid}${place} get slower in the last 15 minutes, and how do I fix it?`;
    case 'alert':
      return `Explain the firing alert ${quote(what)}${place}: why it fires and how to fix it.`;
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
