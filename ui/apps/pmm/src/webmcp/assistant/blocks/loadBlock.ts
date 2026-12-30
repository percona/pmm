import { type MetricsRange, queryInstant, queryRange } from 'api/metrics';
import { getProblems } from 'api/problems';
import { getQueryDetail, getTopQueries } from 'api/qan';
import type { MetricSeries } from 'types/metrics.types';
import type {
  Block,
  BlockSeries,
  BlockSnapshot,
  BlockType,
} from './blocks.types';
import type { Period } from './parseBlock';

// One per series color of peak-ui, so that no two share one.
const MAX_SERIES = 7;
const MAX_POINTS = 300;
// Seconds. A step under the metrics' own resolution only repeats samples.
const MIN_STEP = 15;
// They name a series only when no other label tells it apart.
const ID_LABELS = new Set([
  'agent_id',
  'instance',
  'job',
  'machine_id',
  'node_id',
  'service_id',
]);

// The queries worked and there is nothing to draw.
export class NoDataError extends Error {}

type BlockOf<T extends BlockType> = Extract<Block, { type: T }>;
type DataOf<T extends BlockType> = BlockSnapshot<T>['data'];

interface Context {
  period: Period;
  signal: AbortSignal;
  getDatasourceUid: () => Promise<string>;
}

const toRange = ({ from, to }: Period): MetricsRange => {
  const start = from.getTime() / 1000;
  const end = to.getTime() / 1000;
  return {
    start,
    end,
    step: Math.max(MIN_STEP, Math.ceil((end - start) / MAX_POINTS)),
  };
};

// The line breaks end a comment in the model's expression.
const wrap = (call: string, expr: string) => `${call}(\n${expr}\n))`;

// How many series a query matches when it filled its limit: one more request, but never all of their data.
const countSeries = async (
  uid: string,
  expr: string,
  shown: number,
  limit: number,
  end: number,
  signal: AbortSignal
) => {
  if (shown < limit) {
    return shown;
  }
  const [count] = await queryInstant(uid, wrap('count(', expr), end, signal);
  return Math.max(shown, count?.value ?? 0);
};

const queryOneValue = async (
  uid: string,
  name: string,
  expr: string,
  end: number,
  signal: AbortSignal
) => {
  const samples = await queryInstant(uid, wrap('topk(2, ', expr), end, signal);
  if (samples.length === 0) {
    throw new NoDataError(`${name} returned no data at the end of the period`);
  }
  if (samples.length > 1) {
    throw new Error(
      `${name} must return one series and returned several; aggregate it, for example with sum()`
    );
  }
  return samples[0].value;
};

const lastValue = ({ points }: Pick<BlockSeries, 'points'>) =>
  points[points.length - 1][1];

const fillLegend = (legend: string, labels: Record<string, string>) =>
  legend.replace(
    /\{\{\s*(\w+)\s*\}\}/g,
    (_, name: string) => labels[name] ?? ''
  );

// Names the series of one query by its legend, and adds the labels that tell them apart when that isn't enough. Sorts them
// by name, so that a series keeps its color when the block loads again.
const nameSeries = (
  series: MetricSeries[],
  { expr, legend = '' }: { expr: string; legend?: string },
  isOnlyQuery: boolean,
  title: string
): BlockSeries[] => {
  const differing = [
    ...new Set(series.flatMap(({ labels }) => Object.keys(labels))),
  ].filter((name) =>
    series.some(({ labels }) => labels[name] !== series[0].labels[name])
  );
  const nameWith = (labelNames: string[]) =>
    series.map(
      ({ labels }) =>
        [
          fillLegend(legend, labels) || (isOnlyQuery ? '' : expr),
          ...labelNames.map((name) => labels[name]),
        ]
          .filter(Boolean)
          .join(' ') || title
    );
  const readable = differing.filter((name) => !ID_LABELS.has(name));
  const ids = differing.filter((name) => ID_LABELS.has(name));
  const candidates = [
    nameWith([]),
    nameWith(readable),
    nameWith([...readable, ...ids]),
  ];
  const names =
    candidates.find((names) => new Set(names).size === names.length) ??
    candidates[2];
  return series
    .map(({ points }, i) => ({ name: names[i], points }))
    .sort((a, b) => a.name.localeCompare(b.name, 'en', { numeric: true }));
};

const loadTimeseries = async (
  { queries, threshold, title }: BlockOf<'timeseries'>,
  { period, signal, getDatasourceUid }: Context
): Promise<DataOf<'timeseries'>> => {
  const uid = await getDatasourceUid();
  const range = toRange(period);
  const results = await Promise.all(
    queries.map(async (query, i) => {
      const series = await queryRange(
        uid,
        wrap(`topk_last(${MAX_SERIES}, `, query.expr),
        range,
        signal
      );
      if (series.length === 0) {
        throw new NoDataError(`query ${i + 1} returned no data in this period`);
      }
      return {
        series: nameSeries(series, query, queries.length === 1, title),
        total: await countSeries(
          uid,
          query.expr,
          series.length,
          MAX_SERIES,
          range.end,
          signal
        ),
      };
    })
  );
  let series = results.flatMap((result) => result.series);
  const total = results.reduce((sum, result) => sum + result.total, 0);
  if (series.length > MAX_SERIES) {
    const highest = [...series]
      .sort((a, b) => lastValue(b) - lastValue(a))
      .slice(0, MAX_SERIES);
    series = series.filter((item) => highest.includes(item));
  }

  return {
    series,
    leftOut: total - series.length,
    step: range.step,
    threshold: threshold && {
      label: threshold.label,
      value:
        threshold.value ??
        (await queryOneValue(
          uid,
          'the threshold expr',
          threshold.expr ?? '',
          range.end,
          signal
        )),
    },
  };
};

const loadStat = async (
  { query }: BlockOf<'stat'>,
  { period, signal, getDatasourceUid }: Context
): Promise<DataOf<'stat'>> => {
  const uid = await getDatasourceUid();
  const range = toRange(period);
  const value = await queryOneValue(uid, 'the query', query, range.end, signal);
  const [trend] = await queryRange(
    uid,
    wrap('topk_last(1, ', query),
    range,
    signal
  );
  return { value, points: trend?.points ?? [], step: range.step };
};

const loadBars = async (
  { query, labelName, limit }: BlockOf<'bars'>,
  { period, signal, getDatasourceUid }: Context
): Promise<DataOf<'bars'>> => {
  const uid = await getDatasourceUid();
  const { end } = toRange(period);
  const samples = await queryInstant(
    uid,
    wrap(`topk(${limit}, `, query),
    end,
    signal
  );
  if (samples.length === 0) {
    throw new NoDataError(
      'the query returned no data at the end of the period'
    );
  }
  const bars = samples
    .map(({ labels, value }) => ({ label: labels[labelName] ?? '', value }))
    .sort((a, b) => b.value - a.value);
  if (bars.some(({ label }) => label === '')) {
    throw new Error(`some series have no label ${labelName}`);
  }
  if (new Set(bars.map(({ label }) => label)).size < bars.length) {
    throw new Error(
      `several series share a value of ${labelName}; aggregate them, for example with sum by (${labelName})`
    );
  }
  if (bars.some(({ value }) => value < 0)) {
    throw new Error("bars can't show negative values; use timeseries");
  }
  const total = await countSeries(uid, query, bars.length, limit, end, signal);
  return { bars, leftOut: total - bars.length };
};

const qanPeriod = ({ from, to }: Period) => ({
  from: from.toISOString(),
  to: to.toISOString(),
});

const loadTopQueries = async (
  { serviceName, orderBy, limit }: BlockOf<'top_queries'>,
  { period, signal }: Context
): Promise<DataOf<'top_queries'>> => {
  const data = await getTopQueries(
    serviceName,
    orderBy,
    limit,
    qanPeriod(period),
    signal
  );
  if (data.queries.length === 0) {
    throw new NoDataError(
      `Query Analytics has no queries for the service ${serviceName} in this period`
    );
  }
  return data;
};

const loadQuery = async (
  { serviceName, queryid }: BlockOf<'query'>,
  { period, signal }: Context
): Promise<DataOf<'query'>> => {
  const detail = await getQueryDetail(
    serviceName,
    queryid,
    qanPeriod(period),
    signal
  );
  if (!detail) {
    throw new NoDataError(
      `Query Analytics has no query ${queryid} for the service ${serviceName} in this period`
    );
  }
  return detail;
};

// Problems are those of now, whatever the period, and none is an answer too.
const loadProblems = async (
  block: BlockOf<'problems'>,
  { signal }: Context
): Promise<BlockSnapshot<'problems'>> => {
  const data = await getProblems(block, signal);
  const now = new Date().toISOString();
  return { ...block, from: now, to: now, fetchedAt: now, data };
};

// Runs a block's queries once, as the signed-in user. A block without data fails, so that the model can correct it.
export const loadBlock = async (
  block: Block,
  context: Context
): Promise<BlockSnapshot> => {
  const meta = {
    ...qanPeriod(context.period),
    fetchedAt: new Date().toISOString(),
  };
  switch (block.type) {
    case 'timeseries':
      return { ...block, ...meta, data: await loadTimeseries(block, context) };
    case 'stat':
      return { ...block, ...meta, data: await loadStat(block, context) };
    case 'bars':
      return { ...block, ...meta, data: await loadBars(block, context) };
    case 'top_queries':
      return { ...block, ...meta, data: await loadTopQueries(block, context) };
    case 'query':
      return { ...block, ...meta, data: await loadQuery(block, context) };
    case 'problems':
      return loadProblems(block, context);
  }
};
