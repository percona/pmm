import { createRef } from 'react';
import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { renderInTheme, testTheme } from '../../../test-utils';
import { CHARTS_TOOLTIP_TIME } from '../charts.constants';
import { resolveTimeZone } from '../charts.utils';
import TimeSeriesChart from './time-series-chart';
import {
  TIME_SERIES_CHART_DATE_TICK,
  TIME_SERIES_CHART_TIME_TICK,
} from './time-series-chart.constants';
import { median, valueRange, zoneTicks } from './time-series-chart.utils';

const HOUR = 60 * 60 * 1000;
const points = (values: number[]) =>
  values.map((value, index) => ({ timestamp: index * HOUR, value }));
const oplog = { label: 'Oplog window', data: points([3, 2.5, 2, 1.5]) };
const lag = { label: 'Replication lag', data: points([0.2, 0.4, 0.1, 0.3]) };
const hours = (value: number) => `${value} h`;
const at = (hoursFromStart: number[]) =>
  hoursFromStart.map((hour) => ({ timestamp: hour * HOUR, value: 1 }));

const lines = (container: HTMLElement) =>
  container.querySelectorAll('.MuiLineChart-line');
const xTicks = (container: HTMLElement) =>
  [...container.querySelectorAll('.MuiChartsAxis-directionX text')].map(
    (tick) => tick.textContent
  );
const yTicks = (container: HTMLElement) =>
  [...container.querySelectorAll('.MuiChartsAxis-directionY text')].map(
    (tick) => tick.textContent
  );

// jsdom has no layout, so every character gets a width of 7 px.
const measureText = () =>
  vi
    .spyOn(Element.prototype, 'getBoundingClientRect')
    .mockImplementation(function (this: Element) {
      const lines = (this.textContent ?? '').split('\n');
      const width = 7 * Math.max(...lines.map((line) => line.length));
      return new DOMRect(0, 0, width, 12);
    });

describe('TimeSeriesChart', () => {
  afterEach(() => vi.restoreAllMocks());

  it('draws one line per series in a group named by its title', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart title="Oplog" series={[oplog, lag]} width={400} />
    );

    expect(screen.getByRole('group', { name: 'Oplog' })).toHaveAttribute(
      'aria-busy',
      'false'
    );
    expect(lines(container)).toHaveLength(2);
  });

  it('announces the given label instead of the title', () => {
    renderInTheme(
      <TimeSeriesChart
        title="Oplog"
        ariaLabel="Oplog window over the last 7 days"
        series={[oplog]}
        width={400}
      />
    );

    expect(screen.getByRole('group')).toHaveAccessibleName(
      'Oplog window over the last 7 days'
    );
  });

  it('draws a lone series in primary and several in the chart colors by position', () => {
    const strokes = (container: HTMLElement) =>
      [...lines(container)].map((line) => line.getAttribute('stroke'));
    const { charts, primary } = testTheme.palette;

    const { container: one } = renderInTheme(
      <TimeSeriesChart series={[oplog]} width={400} />
    );
    const { container: two } = renderInTheme(
      <TimeSeriesChart series={[oplog, lag]} width={400} />
    );

    expect(strokes(one)).toEqual([primary.main]);
    expect(strokes(two)).toEqual([charts.chart1, charts.chart2]);
  });

  it('lists every series in the legend when there are several', () => {
    renderInTheme(<TimeSeriesChart series={[oplog, lag]} width={400} />);

    expect(
      screen.getAllByRole('listitem').map((item) => item.textContent)
    ).toEqual(['Oplog window', 'Replication lag']);
  });

  it('leaves out the legend for a single series without a threshold', () => {
    renderInTheme(<TimeSeriesChart series={[oplog]} width={400} />);

    expect(screen.queryByRole('list')).not.toBeInTheDocument();
  });

  it('draws the threshold as a dashed line named only in the legend', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[oplog]}
        threshold={{ value: 1, label: '1 h target' }}
        width={400}
      />
    );

    const line = container.querySelector('.MuiChartsReferenceLine-line');
    expect(line).toHaveStyle({ strokeDasharray: '4 4' });
    expect(
      container.querySelector('.MuiChartsReferenceLine-label')?.textContent
    ).toBe('');
    const items = screen.getAllByRole('listitem');
    expect(items.map((item) => item.textContent)).toEqual([
      'Oplog window',
      '1 h target',
    ]);
    expect(items[0].querySelector('path')).not.toHaveStyle({
      strokeDasharray: '2 2',
    });
    expect(items[1].querySelector('path')).toHaveStyle({
      strokeDasharray: '2 2',
    });
  });

  it('widens the value axis to show a threshold above every value', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[lag]}
        threshold={{ value: 2, label: 'limit' }}
        valueFormatter={hours}
        width={400}
      />
    );

    const ticks = yTicks(container);
    expect(ticks).toContain('0 h');
    expect(ticks).toContain('2 h');
  });

  it('puts a labelled tick at the top of the value axis', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Rows', data: points([120, 230]) }]}
        width={400}
      />
    );

    expect(yTicks(container).at(-1)).toBe('250');
  });

  it.each([
    ['0', '500K', '1M', '1.5M', '2M'],
    ['0 GB', '0.5 GB', '1 GB', '1.5 GB', '2 GB'],
    ['-1', '-0.5', '0', '0.5', '1'],
  ])(
    'shows every value label in full when the ends are shorter: %s, %s',
    (...labels) => {
      measureText();
      const top = labels.length - 1;
      const { container } = renderInTheme(
        <TimeSeriesChart
          series={[{ label: 'Rows', data: points([0, top - 0.5]) }]}
          valueFormatter={(value) => labels[value]}
          width={400}
        />
      );

      expect(yTicks(container)).toEqual(labels);
    }
  );

  it('shows the label of a tick at the end of the time axis in full', () => {
    measureText();
    const { container } = renderInTheme(
      <TimeSeriesChart
        title="Oplog"
        series={[oplog]}
        timeZone="utc"
        width={400}
      />
    );

    expect(xTicks(container).at(-1)).toBe('03:00');
  });

  it('formats the value axis and the tooltip with the given formatters', async () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[oplog]}
        valueFormatter={hours}
        timeFormatter={(time) => `hour ${time.getTime() / HOUR}`}
        width={400}
      />
    );
    expect(yTicks(container)).toContain('3 h');

    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });

    const tooltip = (await screen.findByText('hour 0')).closest(
      '.MuiChartsTooltip-paper'
    );
    expect(tooltip).toHaveTextContent('Oplog window');
    expect(tooltip).toHaveTextContent('3 h');
  });

  it('fills the area only under series that ask for it', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart series={[{ ...oplog, area: true }, lag]} width={400} />
    );

    expect(container.querySelectorAll('.MuiLineChart-area')).toHaveLength(1);
  });

  it('lines up series measured at different times on one axis', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[oplog, { label: 'Late', data: points([0, 0, 0, 0, 5]) }]}
        width={400}
      />
    );

    expect(lines(container)).toHaveLength(2);
  });

  it('marks a series that has a single point, so it still shows', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[
          oplog,
          { label: 'New member', data: points([0, 0, 0, 2]).slice(-1) },
        ]}
        width={400}
      />
    );

    expect(container.querySelectorAll('.MuiLineChart-mark')).toHaveLength(1);
  });

  it('lists a threshold that shares a series label as its own entry', () => {
    renderInTheme(
      <TimeSeriesChart
        series={[{ ...oplog, label: 'Target' }]}
        threshold={{ value: 1, label: 'Target' }}
        width={400}
      />
    );

    expect(screen.getAllByRole('listitem')).toHaveLength(2);
  });

  it('keeps float noise from adding an empty band to the value axis', () => {
    expect(valueRange([[-0.30000000000000004, 0.05]]).min).toBe(-0.3);
  });

  it('breaks the line at readings that are not finite numbers', () => {
    const data = points(
      Array.from({ length: 20 }, (_, index) =>
        index === 10 ? Number.NaN : index === 15 ? Number.POSITIVE_INFINITY : 3
      )
    );
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Ratio', data }]}
        valueFormatter={hours}
        width={400}
      />
    );

    const path = lines(container)[0].getAttribute('d') ?? '';
    expect(path).toMatch(/^M/);
    expect(path).not.toMatch(/NaN|Infinity/);
    expect(path.match(/M/g)).toHaveLength(3);
    expect(yTicks(container)).toContain('3 h');
  });

  it('breaks the line where a step has no sample', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Lag', data: at([0, 1, 2, 5, 6]) }]}
        step={HOUR}
        width={400}
      />
    );

    expect(lines(container)[0].getAttribute('d')?.match(/M/g)).toHaveLength(2);
  });

  it('breaks the line at a gap over twice the usual spacing when no step is given', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Lag', data: at([0, 1, 2, 3, 10, 11, 12]) }]}
        width={400}
      />
    );

    expect(lines(container)[0].getAttribute('d')?.match(/M/g)).toHaveLength(2);
  });

  it('marks a lone sample between two gaps', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Lag', data: at([0, 1, 4, 7, 8]) }]}
        step={HOUR}
        width={400}
      />
    );

    expect(container.querySelectorAll('.MuiLineChart-mark')).toHaveLength(1);
  });

  it('spans the time axis from the given start to the given end', () => {
    const week = 7 * 24;
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Lag', data: at([week - 3, week - 2, week - 1]) }]}
        from={0}
        to={week * HOUR}
        timeZone="utc"
        width={600}
      />
    );

    const day = new Intl.DateTimeFormat(undefined, {
      ...TIME_SERIES_CHART_DATE_TICK,
      timeZone: 'UTC',
    }).format;
    expect(xTicks(container)[0]).toBe(day(0));
    expect(xTicks(container).at(-1)).toBe(day(week * HOUR));
  });

  it('labels ticks and the default tooltip time on a 24-hour clock', async () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Lag', data: at([12, 13, 14]) }]}
        timeZone="utc"
        width={400}
      />
    );

    const utc = (options: Intl.DateTimeFormatOptions) =>
      new Intl.DateTimeFormat(undefined, {
        ...options,
        timeZone: 'UTC',
      }).format(13 * HOUR);
    expect(xTicks(container)).toContain(utc(TIME_SERIES_CHART_TIME_TICK));
    expect(xTicks(container).join(' ')).not.toMatch(/AM|PM/);
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    const times = await screen.findAllByText(utc(CHARTS_TOOLTIP_TIME));
    expect(times.map((time) => time.textContent).join(' ')).not.toMatch(
      /AM|PM/
    );
  });

  it('marks a lone reading next to readings that are not finite', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[{ label: 'Lag', data: points([Number.NaN, 2]) }]}
        width={400}
      />
    );

    expect(container.querySelectorAll('.MuiLineChart-mark')).toHaveLength(1);
  });

  it('leaves a step above a maximum that lands on the top tick', () => {
    expect(valueRange([[0, 4, 10]]).max).toBe(12);
    expect(valueRange([[0, 9]]).max).toBe(10);
    expect(valueRange([[0, 0]]).max).toBe(1);
  });

  it('labels the time axis and the default tooltip in UTC when asked', async () => {
    const utc = (options: Intl.DateTimeFormatOptions) => (time: number) =>
      new Intl.DateTimeFormat(undefined, {
        ...options,
        timeZone: 'UTC',
      }).format(time);
    const { container } = renderInTheme(
      <TimeSeriesChart series={[oplog]} timeZone="utc" width={400} />
    );

    expect(xTicks(container)[0]).toBe(utc(TIME_SERIES_CHART_TIME_TICK)(0));
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    expect(
      await screen.findByText(utc(CHARTS_TOOLTIP_TIME)(0))
    ).toBeInTheDocument();
  });

  it('places and labels ticks on whole hours of an IANA zone', async () => {
    const twelveHours = {
      label: 'Oplog window',
      data: points(Array.from({ length: 13 }, (_, index) => index)),
    };
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[twelveHours]}
        timeZone="Asia/Kolkata"
        width={400}
      />
    );

    const kolkata = (options: Intl.DateTimeFormatOptions) =>
      new Intl.DateTimeFormat(undefined, {
        ...options,
        timeZone: 'Asia/Kolkata',
      }).format;
    const sixAmInKolkata = kolkata(TIME_SERIES_CHART_TIME_TICK)(
      Date.UTC(1970, 0, 1, 0, 30)
    );
    expect(xTicks(container)[0]).toBe(sixAmInKolkata);
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    expect(
      await screen.findByText(kolkata(CHARTS_TOOLTIP_TIME)(0))
    ).toBeInTheDocument();
  });

  it("puts day ticks on the zone's midnights across a daylight-saving change", () => {
    const ticks = zoneTicks(
      new Date(Date.UTC(2026, 9, 31, 12)),
      new Date(Date.UTC(2026, 10, 3, 12)),
      'America/New_York',
      true
    ).map((tick) => tick.getTime());

    expect(ticks).toEqual([
      Date.UTC(2026, 10, 1, 4),
      Date.UTC(2026, 10, 2, 5),
      Date.UTC(2026, 10, 3, 5),
    ]);
  });

  it('finds ticks inside the hour that falls back', () => {
    const ticks = zoneTicks(
      new Date(Date.UTC(2026, 10, 1, 5, 47)),
      new Date(Date.UTC(2026, 10, 1, 6, 13)),
      'America/New_York',
      false
    );

    expect(ticks.map((tick) => tick.getTime())).toEqual(
      [50, 55, 60, 65, 70].map((minute) => Date.UTC(2026, 10, 1, 5, minute))
    );
  });

  it('takes the middle of an even number of spacings as their mean', () => {
    expect(median([1, 1, 4, 7])).toBe(2.5);
    expect(median([3, 1, 2])).toBe(2);
  });

  it('draws series sampled at different times as lines, with only measured values in the tooltip', async () => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[
          { label: 'Primary', data: at([0, 2, 4, 6]) },
          { label: 'Secondary', data: at([1, 3, 5, 7]) },
        ]}
        timeFormatter={(time) => `hour ${time.getTime() / HOUR}`}
        width={400}
      />
    );

    expect(lines(container)).toHaveLength(2);
    expect(container.querySelectorAll('.MuiLineChart-mark')).toHaveLength(0);
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    const tooltip = (await screen.findByText('hour 1')).closest(
      '.MuiChartsTooltip-paper'
    );
    expect(tooltip).toHaveTextContent('Secondary');
    expect(tooltip).not.toHaveTextContent('Primary');
  });

  it("skips the hour that daylight saving removes from the zone's hour ticks", () => {
    const ticks = zoneTicks(
      new Date(Date.UTC(2026, 2, 8, 5)),
      new Date(Date.UTC(2026, 2, 8, 13)),
      'America/New_York',
      false
    );

    expect(ticks.map((tick) => tick.getTime())).toEqual(
      Array.from({ length: 9 }, (_, index) => Date.UTC(2026, 2, 8, 5 + index))
    );
    expect(
      ticks.map((tick) =>
        tick.toLocaleTimeString('en-US', {
          hour: 'numeric',
          timeZone: 'America/New_York',
        })
      )
    ).not.toContain('2 AM');
  });

  it.each([
    {
      zone: 'America/New_York',
      timeZone: 'America/New_York',
      fallBack: Date.UTC(2026, 10, 1, 5, 30),
    },
    {
      zone: 'Europe/Rome',
      timeZone: 'Europe/Rome',
      fallBack: Date.UTC(2026, 9, 25, 0, 30),
    },
    {
      zone: 'Europe/Rome as the viewer zone',
      timeZone: undefined,
      fallBack: Date.UTC(2026, 9, 25, 0, 30),
    },
  ])(
    'keeps the two readings of a repeated hour apart in $zone',
    async ({ timeZone, fallBack }) => {
      vi.stubEnv('TZ', 'Europe/Rome');
      try {
        await expectDistinctTooltips(fallBack, timeZone);
      } finally {
        vi.unstubAllEnvs();
      }
    }
  );

  const expectDistinctTooltips = async (
    fallBack: number,
    timeZone?: string
  ) => {
    const { container } = renderInTheme(
      <TimeSeriesChart
        series={[
          {
            label: 'Lag',
            data: [
              { timestamp: fallBack, value: 1 },
              { timestamp: fallBack + HOUR, value: 2 },
            ],
          },
        ]}
        timeZone={timeZone}
        timeFormatter={(time) => time.toISOString()}
        width={400}
      />
    );
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;

    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    expect(
      await screen.findByText(new Date(fallBack).toISOString())
    ).toBeInTheDocument();
    await act(async () => {
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    expect(
      await screen.findByText(new Date(fallBack + HOUR).toISOString())
    ).toBeInTheDocument();
  };

  it('falls back to the viewer time zone for an unknown zone', () => {
    const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
    expect(resolveTimeZone('local')).toBe(local);
    expect(resolveTimeZone('utc')).toBe('UTC');
    expect(resolveTimeZone('Not/A_Zone')).toBe(local);
    expect(() =>
      renderInTheme(
        <TimeSeriesChart series={[oplog]} timeZone="Not/A_Zone" width={400} />
      )
    ).not.toThrow();
  });

  it('shows a placeholder and reports busy while loading', () => {
    const { container } = renderInTheme(
      <TimeSeriesChart title="Oplog" series={[oplog]} height={120} loading />
    );

    expect(screen.getByRole('group', { name: 'Oplog' })).toHaveAttribute(
      'aria-busy',
      'true'
    );
    expect(container.querySelector('.MuiSkeleton-rounded')).toHaveStyle({
      height: '120px',
    });
    expect(container.querySelector('svg')).not.toBeInTheDocument();
  });

  it.each([
    ['no series', []],
    ['series without points', [{ label: 'Oplog window', data: [] }]],
  ])('says there is no data for %s', (_name, series) => {
    const { container } = renderInTheme(<TimeSeriesChart series={series} />);

    expect(screen.getByText('No data')).toBeInTheDocument();
    expect(container.querySelector('svg')).not.toBeInTheDocument();
  });

  it('shows the given empty text', () => {
    renderInTheme(
      <TimeSeriesChart series={[]} emptyText="No replica set members" />
    );

    expect(screen.getByText('No replica set members')).toBeInTheDocument();
  });

  it('forwards the ref and passes other props to the root', () => {
    const ref = createRef<HTMLDivElement>();
    renderInTheme(
      <TimeSeriesChart ref={ref} series={[oplog]} width={400} id="oplog" />
    );

    expect(ref.current).toBe(screen.getByRole('group'));
    expect(ref.current).toHaveAttribute('id', 'oplog');
  });
});
