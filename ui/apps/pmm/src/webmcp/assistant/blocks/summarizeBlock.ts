import type { TopQuery } from 'types/qan.types';
import type { BlockSnapshot } from './blocks.types';
import { describeSkipped } from '../problems/problems.utils';
import { formatValue } from './blocks.utils';
import { seriesStats } from './seriesStats';

const MAX_NAME = 60;

const clip = (name: string) =>
  name.length > MAX_NAME ? `${name.slice(0, MAX_NAME - 1)}…` : name;

const left = (count: number, what: string) =>
  count > 0
    ? [`${count} more ${what} matched and are not shown: only the highest are.`]
    : [];

const queryNumbers = ({
  load,
  latency,
  count,
}: Pick<TopQuery, 'load' | 'latency' | 'count'>) =>
  `${formatValue(load)}, avg ${formatValue(latency, 's')}, ${formatValue(count)} calls`;

// What a block shows, line by line. Query text can hold literal values that pmm_top_queries masks for the model, so a
// query goes by its ID unless its text is asked for.
export const describeBlock = (
  snapshot: BlockSnapshot,
  nameQuery = ({ queryid }: Pick<TopQuery, 'queryid' | 'fingerprint'>) =>
    queryid
): string[] => {
  switch (snapshot.type) {
    case 'timeseries': {
      const format = (value: number) => formatValue(value, snapshot.unit);
      const { series, leftOut, threshold } = snapshot.data;
      return [
        ...series.map(({ name, points }) => {
          const { min, avg, max, last, change } = seriesStats(points);
          return [
            `- ${clip(name)}: min ${format(min)}, avg ${format(avg)}, max ${format(max)}, last ${format(last)}`,
            ...(change
              ? [
                  `level changed at ${new Date(change.at * 1000).toISOString()} from ${format(change.before)} to ${format(change.after)}`,
                ]
              : []),
          ].join('; ');
        }),
        ...left(leftOut, 'series'),
        ...(threshold
          ? [`Line ${clip(threshold.label)}: ${format(threshold.value)}`]
          : []),
      ];
    }
    case 'stat':
      return [
        `Value at the end: ${formatValue(snapshot.data.value, snapshot.unit)}`,
      ];
    case 'bars':
      return [
        ...snapshot.data.bars.map(
          ({ label, value }) =>
            `- ${clip(label)}: ${formatValue(value, snapshot.unit)}`
        ),
        ...left(snapshot.data.leftOut, 'bars'),
      ];
    case 'top_queries':
      return snapshot.data.queries.map(
        (query) => `- ${nameQuery(query)}: load ${queryNumbers(query)}`
      );
    case 'query':
      return [`Load ${queryNumbers(snapshot.data)}`];
    case 'problems': {
      const { problems, total, skipped } = snapshot.data;
      return [
        ...problems.map(({ severity, what, serviceName, nodeName }) =>
          [
            `- ${severity}`,
            clip(what),
            ...(serviceName || nodeName
              ? [clip(serviceName ?? nodeName ?? '')]
              : []),
          ].join(' | ')
        ),
        ...(total === 0 ? ['No problems found.'] : []),
        ...left(total - problems.length, 'problems'),
        ...(skipped.length > 0 ? [describeSkipped(skipped)] : []),
      ];
    }
  }
};

// What the model learns about a block it drew: enough to write about it, not to draw it again.
export const summarizeBlock = (snapshot: BlockSnapshot) =>
  [
    `Drew the ${snapshot.type} block, ${snapshot.from} to ${snapshot.to}.`,
    ...describeBlock(snapshot),
    'The user sees this block: write the one or two numbers that answer the question, not the rest of its data.',
  ].join('\n');
