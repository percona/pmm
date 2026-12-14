import { type Meta, type StoryObj } from '@storybook/react';
import * as DocBlock from '@storybook/addon-docs/blocks';
import Box from '@mui/material/Box';
import ThemedModePanel from '../../../storybook/themed-mode-panel';
import { makeSeries } from '../charts.utils';
import TimeSeriesChart from './time-series-chart';
import type { TimeSeriesChartProps } from './time-series-chart.types';

const HOUR = 60 * 60 * 1000;
const week = { points: 7 * 24, stepMs: HOUR };

const oplogWindow = makeSeries({
  seed: 5,
  base: 3.4,
  spread: 0.08,
  ...week,
}).map((point, index) => ({
  ...point,
  value: Math.max(0.9, point.value - index * 0.014),
}));
const replicationLag = makeSeries({
  seed: 9,
  base: 0.3,
  spread: 0.06,
  ...week,
}).map((point, index) => ({
  ...point,
  value:
    Math.min(point.value, 0.5) +
    3.5 * Math.exp(-(((index % 24) - 18) ** 2) / 2),
}));
const minLag = replicationLag.map((point) => ({
  ...point,
  value: Math.round(point.value * 30) / 100,
}));

const hours = (value: number) => `${Number(value.toFixed(1))} h`;
const seconds = (value: number) => `${Number(value.toFixed(1))} s`;
const dateTime = (time: Date) =>
  time.toLocaleString('en-US', {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: 'UTC',
  });

const oplogArgs: TimeSeriesChartProps = {
  title: 'Oplog window (min across members)',
  ariaLabel: 'Oplog window, minimum across members, over the last 7 days',
  series: [
    { label: 'Oplog window', data: oplogWindow, color: 'primary', area: true },
  ],
  valueFormatter: hours,
  timeFormatter: dateTime,
  timeZone: 'utc',
};
const target = { value: 1, label: '1 h target' };

const twoSeriesArgs: TimeSeriesChartProps = {
  title: 'Replication lag',
  ariaLabel: 'Highest and lowest replication lag over the last 7 days',
  series: [
    { label: 'Highest member', data: replicationLag },
    { label: 'Lowest member', data: minLag },
  ],
  valueFormatter: seconds,
  timeFormatter: dateTime,
  timeZone: 'utc',
};

const meta: Meta<typeof TimeSeriesChart> = {
  title: 'Data display/Charts/Time Series Chart',
  component: TimeSeriesChart,
  tags: ['autodocs', 'experimental'],
  parameters: {
    layout: 'padded',
    docs: {
      description: {
        component: [
          'A line chart over time with axes, for a panel that answers one question about a trend, such as whether the oplog window stays above its target. Built on the MIT `LineChart` from `@mui/x-charts`. Each series is a list of `{ timestamp, value }` points, the same shape as a `Sparkline`; series measured at different times share one axis.',
          '',
          "The time axis shows dates for ranges over a day and times of day otherwise, in the viewer's time zone unless `timeZone` names `utc` or an IANA zone, such as the user's PMM preference; a custom `timeFormatter` should use the same zone, so the tooltip matches the ticks. `valueFormatter` labels the value axis and the tooltip, so pass values in a unit whose round numbers read well (hours for an oplog window, not seconds). The value axis starts at 0, keeps a step of room above a maximum that would otherwise sit on its top edge, and stretches to include `threshold`, a dashed reference line named in the legend, so its label never covers the data.",
          '',
          'The legend sits next to the `title` whenever there is more than one line to tell apart: several series, or a series and a threshold. Tab focuses the chart and the arrow keys step through the points, with the tooltip announcing each; the chart is a group named by `ariaLabel`, or by its `title`.',
        ].join('\n'),
      },
      page: () => (
        <>
          <DocBlock.Title />
          <DocBlock.Subtitle />
          <DocBlock.Description />
          <DocBlock.Primary />
          <DocBlock.Controls />
          <DocBlock.Stories />
        </>
      ),
    },
  },
  args: oplogArgs,
  argTypes: {
    series: { control: false },
    threshold: { control: 'object' },
    title: { control: 'text' },
    emptyText: { control: 'text' },
    valueFormatter: { control: false },
    timeFormatter: { control: false },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const narrow: NonNullable<Story['decorators']> = [
  (Story) => (
    <Box sx={{ maxWidth: 640 }}>
      <Story />
    </Box>
  ),
];

export const Playground: Story = { decorators: narrow };

export const SingleSeries: Story = {
  decorators: narrow,
  name: 'Single series',
  args: {
    title: 'Replication lag (max)',
    ariaLabel: 'Maximum replication lag over the last 7 days',
    series: [
      {
        label: 'Replication lag',
        data: replicationLag,
        color: 'chart3',
        area: true,
      },
    ],
    height: 140,
    valueFormatter: seconds,
  },
};

export const TwoSeries: Story = {
  decorators: narrow,
  name: 'Two series',
  args: twoSeriesArgs,
};

export const Threshold: Story = {
  decorators: narrow,
  name: 'With a threshold',
  args: { threshold: target },
  parameters: {
    docs: {
      description: {
        story:
          'The oplog window against its 1 h target. The threshold gets a legend entry with a dashed swatch, so a single series still has a legend.',
      },
    },
  },
};

export const HoursRange: Story = {
  decorators: narrow,
  name: 'Range under a day',
  args: {
    title: 'Oplog window, last 12 hours',
    ariaLabel: 'Oplog window, minimum across members, over the last 12 hours',
    series: [
      {
        label: 'Oplog window',
        data: oplogWindow.slice(-12),
        color: 'primary',
        area: true,
      },
    ],
    threshold: target,
  },
  parameters: {
    docs: {
      description: {
        story: 'A range of a day or less labels the time axis with times.',
      },
    },
  },
};

export const TimeZone: Story = {
  decorators: narrow,
  name: 'In a chosen time zone',
  args: {
    title: 'Oplog window, last 12 hours (Asia/Kolkata)',
    ariaLabel:
      'Oplog window, minimum across members, over the last 12 hours, in Asia/Kolkata time',
    series: [
      {
        label: 'Oplog window',
        data: oplogWindow.slice(-12),
        color: 'primary',
        area: true,
      },
    ],
    threshold: target,
    timeZone: 'Asia/Kolkata',
    timeFormatter: undefined,
  },
  parameters: {
    docs: {
      description: {
        story:
          'The same 12 hours as above in Asia/Kolkata (UTC+5:30): ticks still land on whole hours there, and the default tooltip time is in that zone too.',
      },
    },
  },
};

export const GapsAndWindow: Story = {
  decorators: narrow,
  name: 'Gaps in a fixed window',
  args: {
    title: 'Oplog window, last 7 days',
    ariaLabel:
      'Oplog window over the last 7 days, with no samples for the first 2 days and for 9 hours on day 5',
    series: [
      {
        label: 'Oplog window',
        data: oplogWindow.filter(
          (_, index) => index >= 48 && (index < 100 || index > 108)
        ),
        color: 'primary',
        area: true,
      },
    ],
    threshold: target,
    step: HOUR,
    from: new Date(oplogWindow[0].timestamp),
    to: new Date(oplogWindow[oplogWindow.length - 1].timestamp),
  },
  parameters: {
    docs: {
      description: {
        story:
          'A 7-day window (`from`, `to`) with samples every hour (`step`). Monitoring started two days in, and nothing was collected for nine hours on day five: the axis still covers the whole window, and the line breaks where a step has no sample instead of joining across it.',
      },
    },
  },
};

export const Loading: Story = {
  decorators: narrow,
  args: { loading: true },
};

export const Empty: Story = {
  decorators: narrow,
  name: 'No data',
  args: { series: [{ label: 'Oplog window', data: [] }] },
};

export const ColorModes: Story = {
  name: 'Light and dark mode',
  parameters: { controls: { disable: true } },
  render: (_args, { globals }) => (
    <Box
      sx={{
        display: 'flex',
        flexDirection: { xs: 'column', md: 'row' },
        gap: 2,
      }}
    >
      {(['light', 'dark'] as const).map((mode) => (
        <ThemedModePanel
          key={mode}
          mode={mode}
          themeName={globals.theme ?? 'base'}
        >
          <Box sx={{ display: 'flex', flexDirection: 'column', gap: 3 }}>
            <TimeSeriesChart {...oplogArgs} threshold={target} height={160} />
            <TimeSeriesChart {...twoSeriesArgs} height={140} />
          </Box>
        </ThemedModePanel>
      ))}
    </Box>
  ),
};
