import type { Problems, ProblemSeverity } from 'types/problems.types';

const LEVELS = ['critical', 'warnings', 'notices'] as const;
export type Level = (typeof LEVELS)[number];

const LEVEL_OF: Record<ProblemSeverity, Level> = {
  critical: 'critical',
  error: 'critical',
  warning: 'warnings',
  notice: 'notices',
};

export interface LevelCount {
  count: number;
  // There can be more of this level than PMM Server listed.
  atLeast: boolean;
}

// The problems of each level. The most severe come first, so a cut list is complete before the level of its last one,
// and says nothing about the levels after it.
export const countBySeverity = ({
  problems,
  total,
}: Pick<Problems, 'problems' | 'total'>): Partial<
  Record<Level, LevelCount>
> => {
  const last = problems[problems.length - 1];
  const cutAt =
    last && total > problems.length
      ? LEVELS.indexOf(LEVEL_OF[last.severity])
      : LEVELS.length;

  return Object.fromEntries(
    LEVELS.slice(0, cutAt + 1).map((level, i) => [
      level,
      {
        count: problems.filter(({ severity }) => LEVEL_OF[severity] === level)
          .length,
        atLeast: i === cutAt,
      },
    ])
  );
};
