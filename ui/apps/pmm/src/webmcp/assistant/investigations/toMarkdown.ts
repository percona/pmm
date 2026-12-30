import type { Investigation } from 'types/assistant.types';
import { describeBlock } from '../blocks/summarizeBlock';
import type { EvidenceItem } from './evidence';
import { Messages } from './investigations.messages';
import { code, plain, toSafeMarkdown } from './safeMarkdown';

const TEXTS = ['summary', 'rootCause', 'fix'] as const;

const toLines = (item: EvidenceItem): string[] => {
  if (item.type === 'step') {
    const { label, code: text, period } = item;
    return [
      [
        `- ${plain(label)}`,
        ...(text ? [`: ${code(text)}`] : []),
        ...(period ? [` (${plain(period.from)} to ${plain(period.to)})`] : []),
      ].join(''),
    ];
  }
  const { snapshot } = item;
  const { title, from, to } = snapshot;
  return [
    `- **${plain(title)}** (${from === to ? from : `${from} to ${to}`})`,
    ...(snapshot.type === 'query'
      ? [`  - ${code(snapshot.data.fingerprint || snapshot.queryid)}`]
      : []),
    ...describeBlock(
      snapshot,
      ({ fingerprint, queryid }) => fingerprint || queryid
    ).map((line) => `  - ${plain(line.replace(/^- /, ''))}`),
  ];
};

// An investigation to paste somewhere else, where an image or a link of another user's text would work.
export const toMarkdown = (
  investigation: Investigation,
  evidence: EvidenceItem[]
) => {
  const { title, status, serviceNames, updatedAt } = investigation;
  const section = (heading: string, body: string) =>
    body ? ['', `## ${heading}`, '', body] : [];
  const lines = [
    `# ${plain(title)}`,
    '',
    `- ${Messages.columns.status}: ${Messages.statuses[status]}`,
    ...(serviceNames.length > 0
      ? [`- ${Messages.services}: ${serviceNames.map(plain).join(', ')}`]
      : []),
    `- ${plain(Messages.savedBy(investigation))}`,
    `- ${Messages.columns.updated}: ${updatedAt}`,
    ...TEXTS.flatMap((name) =>
      section(Messages.fields[name], investigation[name])
    ),
    ...section(Messages.evidence, evidence.flatMap(toLines).join('\n')),
    '',
  ];
  return toSafeMarkdown(lines.join('\n'));
};
