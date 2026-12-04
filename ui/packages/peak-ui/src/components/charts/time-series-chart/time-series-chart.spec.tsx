import { createRef } from 'react';
import { act, fireEvent, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderInTheme } from '../../../test-utils';
import TimeSeriesChart from './time-series-chart';
import {
  resolveTimeZone,
  shiftToZone,
  valueRange,
} from './time-series-chart.utils';

const HOUR = 60 * 60 * 1000;
const points = (values: number[]) =>
  values.map((value, index) => ({ timestamp: index * HOUR, value }));
const oplog = { label: 'Oplog window', data: points([3, 2.5, 2, 1.5]) };
const lag = { label: 'Replication lag', data: points([0.2, 0.4, 0.1, 0.3]) };
const hours = (value: number) => `${value} h`;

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

describe('TimeSeriesChart', () => {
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

    expect(xTicks(container)[0]).toBe(
      utc({ hour: '2-digit', minute: '2-digit' })(0)
    );
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    expect(
      await screen.findByText(
        new Date(0).toLocaleString(undefined, { timeZone: 'UTC' })
      )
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

    const sixAmInKolkata = new Intl.DateTimeFormat(undefined, {
      hour: '2-digit',
      minute: '2-digit',
      timeZone: 'Asia/Kolkata',
    }).format(Date.UTC(1970, 0, 1, 0, 30));
    expect(xTicks(container)[0]).toBe(sixAmInKolkata);
    const proxy = container.querySelector(
      '[role="group"] [tabindex="0"]'
    ) as HTMLElement;
    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });
    expect(
      await screen.findByText(
        new Date(0).toLocaleString(undefined, { timeZone: 'Asia/Kolkata' })
      )
    ).toBeInTheDocument();
  });

  it('follows daylight saving when shifting times into a zone', () => {
    const shift = (time: number, zone: string) =>
      shiftToZone([new Date(time)], zone)[0].getTime() - time;

    expect(shift(Date.UTC(2026, 0, 15), 'Asia/Kolkata')).toBe(5.5 * HOUR);
    expect(shift(Date.UTC(2026, 0, 15), 'America/New_York')).toBe(-5 * HOUR);
    expect(shift(Date.UTC(2026, 6, 15), 'America/New_York')).toBe(-4 * HOUR);
  });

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
