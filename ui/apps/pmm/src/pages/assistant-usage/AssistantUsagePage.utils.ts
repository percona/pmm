import type { SparklinePoint } from '@percona/peak-ui';
import type {
  AssistantUsage,
  TokenUsage,
  UsagePeriod,
} from 'types/assistant.types';
import { DAY_MS } from 'webmcp/assistant/blocks/parseBlock';

const toUtcDay = (time: number) => new Date(time).toISOString().slice(0, 10);

// The UTC days that end with the one of now.
export const lastDays = (days: number, now: Date): UsagePeriod => ({
  from: toUtcDay(now.getTime() - (days - 1) * DAY_MS),
  to: toUtcDay(now.getTime()),
});

export const tokensOf = ({ inputTokens, outputTokens }: TokenUsage) =>
  inputTokens + outputTokens;

// The tokens of each day of the period: PMM Server leaves out the days without requests.
export const toDailyTokens = (
  byDay: AssistantUsage['byDay'],
  { from, to }: UsagePeriod
) => {
  const tokens = new Map(
    byDay.map(({ day, usage }) => [day, tokensOf(usage)] as const)
  );
  const points: SparklinePoint[] = [];
  for (let time = Date.parse(from); time <= Date.parse(to); time += DAY_MS) {
    points.push({ timestamp: time, value: tokens.get(toUtcDay(time)) ?? 0 });
  }
  return points;
};
