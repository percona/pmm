import type { Investigation } from 'types/assistant.types';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { describeBlock } from '../blocks/summarizeBlock';
import type { EvidenceItem } from './evidence';
import { Messages } from './investigations.messages';
import { code, plain, toSafeMarkdown } from './safeMarkdown';

// A block as an item of a list, with its numbers under it.
export const blockLines = (snapshot: BlockSnapshot) => {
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
  return blockLines(item.snapshot);
};

// An investigation to paste somewhere else, where an image or a link of another user's text would work.
export const toMarkdown = (
  investigation: Investigation,
  evidence: EvidenceItem[]
) => {
  const {
    title,
    status,
    summary,
    timeline,
    rootCause,
    confidence,
    confidenceReason,
    fix,
    serviceNames,
    ticketId,
    ticketUrl,
    updatedAt,
  } = investigation;
  const { fields } = Messages;
  const section = (heading: string, body: string) =>
    body ? ['', `## ${heading}`, '', body] : [];
  const lines = [
    `# ${plain(title)}`,
    '',
    `- ${Messages.columns.status}: ${Messages.statuses[status]}`,
    ...(serviceNames.length > 0
      ? [`- ${Messages.services}: ${serviceNames.map(plain).join(', ')}`]
      : []),
    ...(ticketId
      ? [
          `- ${Messages.ticket}: ${plain(ticketId)}${ticketUrl && ` (${code(ticketUrl)})`}`,
        ]
      : []),
    `- ${plain(Messages.savedBy(investigation))}`,
    `- ${Messages.columns.updated}: ${updatedAt}`,
    ...section(fields.summary, summary),
    ...section(
      fields.timeline,
      timeline.map(({ time, text }) => `- ${time}: ${plain(text)}`).join('\n')
    ),
    ...section(
      fields.rootCause,
      [
        rootCause,
        confidence &&
          `**${Messages.confidence(confidence)}.** ${plain(confidenceReason)}`.trim(),
      ]
        .filter(Boolean)
        .join('\n\n')
    ),
    ...section(fields.fix, fix),
    ...section(Messages.evidence, evidence.flatMap(toLines).join('\n')),
    '',
  ];
  return toSafeMarkdown(lines.join('\n'));
};
