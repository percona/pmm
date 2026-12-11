import { createRef } from 'react';
import { act, fireEvent, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { lineClasses } from '@mui/x-charts/LineChart';
import { renderInTheme, testTheme } from '../../../test-utils';
import { CHARTS_TOOLTIP_TIME } from '../charts.constants';
import Sparkline from './sparkline';

const data = [3, 7, 2, 9].map((value, index) => ({
  timestamp: index * 60_000,
  value,
}));
const percent = (value: number) => `${value}%`;
const points = (values: number[]) =>
  values.map((value, index) => ({ timestamp: index * 60_000, value }));

describe('Sparkline', () => {
  it('summarizes the latest, lowest and highest value for screen readers', () => {
    renderInTheme(
      <Sparkline data={data} width={200} valueFormatter={percent} />
    );

    expect(screen.getByRole('group')).toHaveAccessibleName(
      'Latest 9%, lowest 2%, highest 9%'
    );
  });

  it('lets keyboard users focus the chart to step through its points', () => {
    const { container } = renderInTheme(<Sparkline data={data} width={200} />);

    expect(
      container.querySelector('[role="group"] [tabindex="0"]')
    ).toBeInTheDocument();
  });

  it('shows the time and value in a tooltip without an empty header cell', async () => {
    renderInTheme(
      <Sparkline
        data={data}
        width={200}
        valueFormatter={percent}
        timeFormatter={(time) => `minute ${time.getTime() / 60_000}`}
      />
    );
    const proxy = document.querySelector<HTMLElement>(
      '[role="group"] [tabindex="0"]'
    )!;

    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });

    const tooltip = await screen.findByText('minute 0');
    const paper = tooltip.closest('.MuiChartsTooltip-paper')!;
    expect(paper).toHaveTextContent('3%');
    expect(paper.querySelector('th')).not.toBeInTheDocument();
  });

  it('shows the default tooltip time in the given time zone', async () => {
    renderInTheme(
      <Sparkline data={data} width={200} timeZone="Asia/Kolkata" />
    );
    const proxy = document.querySelector<HTMLElement>(
      '[role="group"] [tabindex="0"]'
    );

    await act(async () => {
      proxy?.focus();
      fireEvent.keyDown(proxy as HTMLElement, { key: 'ArrowRight' });
    });

    expect(
      await screen.findByText(
        new Intl.DateTimeFormat(undefined, {
          ...CHARTS_TOOLTIP_TIME,
          timeZone: 'Asia/Kolkata',
        }).format(0)
      )
    ).toBeInTheDocument();
  });

  it('announces the given label instead of the summary', () => {
    renderInTheme(
      <Sparkline data={data} width={200} ariaLabel="Load over the last hour" />
    );

    expect(screen.getByRole('group')).toHaveAccessibleName(
      'Load over the last hour'
    );
  });

  it('hides a decorative chart from assistive technology', () => {
    const { container } = renderInTheme(
      <Sparkline data={data} width={200} decorative data-testid="spark" />
    );

    expect(screen.queryByRole('group')).not.toBeInTheDocument();
    expect(screen.getByTestId('spark')).toHaveAttribute('aria-hidden', 'true');
    expect(container.querySelector('[tabindex="0"]')).not.toBeInTheDocument();
  });

  it.each(['bar', 'area'] as const)(
    'draws the %s variant with x-charts',
    (variant) => {
      const { container } = renderInTheme(
        <Sparkline data={data} width={200} variant={variant} />
      );

      expect(container.querySelector('svg')).toBeInTheDocument();
      expect(container.querySelector('[data-flat]')).not.toBeInTheDocument();
    }
  );

  it('draws a dotted baseline in the mark color when every value is 0', () => {
    const flat = data.map((point) => ({ ...point, value: 0 }));
    const { container } = renderInTheme(
      <Sparkline data={flat} height={40} width={200} />
    );

    expect(screen.getByRole('group')).toHaveAccessibleName(
      'Latest 0, lowest 0, highest 0'
    );
    expect(container.querySelector('[data-flat]')).toHaveStyle({
      borderBottom: `2px dotted ${testTheme.palette.primary.main}`,
    });
  });

  it('keeps an all-zero chart navigable by keyboard', async () => {
    const flat = data.map((point) => ({ ...point, value: 0 }));
    const { container } = renderInTheme(
      <Sparkline
        data={flat}
        width={200}
        timeFormatter={(time) => `minute ${time.getTime() / 60_000}`}
      />
    );
    const proxy = container.querySelector<HTMLElement>(
      '[role="group"] [tabindex="0"]'
    )!;

    await act(async () => {
      proxy.focus();
      fireEvent.keyDown(proxy, { key: 'ArrowRight' });
    });

    expect(await screen.findByText('minute 0')).toBeInTheDocument();
  });

  it('draws only the baseline for a decorative all-zero chart', () => {
    const flat = data.map((point) => ({ ...point, value: 0 }));
    const { container } = renderInTheme(
      <Sparkline data={flat} height={40} decorative />
    );

    expect(container.querySelector('[data-flat]')).toBeInTheDocument();
    expect(container.querySelector('svg')).not.toBeInTheDocument();
    expect(container.querySelector('[tabindex="0"]')).not.toBeInTheDocument();
  });

  it('says there is no data when there are no points, without a zero baseline', () => {
    const { container } = renderInTheme(<Sparkline data={[]} />);

    expect(screen.getByRole('img')).toHaveAccessibleName('No data');
    expect(container.querySelector('[data-flat]')).not.toBeInTheDocument();
  });

  it('leaves a gap for a NaN bar and summarizes without it, or closes up with connectGaps', () => {
    const withNaN = points([3, NaN, 2, 9]);
    const barWidth = (container: HTMLElement) =>
      Number(
        container.querySelector('.MuiBarChart-element')!.getAttribute('width')
      );
    const gaps = renderInTheme(
      <Sparkline data={withNaN} width={200} valueFormatter={percent} />
    ).container;
    const joined = renderInTheme(
      <Sparkline data={withNaN} width={200} connectGaps decorative />
    ).container;

    expect(gaps.querySelectorAll('.MuiBarChart-element')).toHaveLength(3);
    expect(joined.querySelectorAll('.MuiBarChart-element')).toHaveLength(3);
    expect(barWidth(joined)).toBeGreaterThan(barWidth(gaps));
    expect(screen.getByRole('group')).toHaveAccessibleName(
      'Latest 9%, lowest 2%, highest 9%'
    );
  });

  it('breaks the area line at a missing value, or joins it with connectGaps', () => {
    const segments = (container: HTMLElement) =>
      container
        .querySelector(`.${lineClasses.line}`)!
        .getAttribute('d')!
        .split('M').length - 1;
    const data = points([1, 2, NaN, 4, 5]);

    const gaps = renderInTheme(
      <Sparkline data={data} width={200} variant="area" />
    ).container;
    const joined = renderInTheme(
      <Sparkline data={data} width={200} variant="area" connectGaps />
    ).container;

    expect(segments(gaps)).toBe(2);
    expect(segments(joined)).toBe(1);
    expect(
      gaps.querySelector('[data-isolated-points]')
    ).not.toBeInTheDocument();
  });

  it('draws a dot for a point with a gap on both sides, without NaN in the paths', () => {
    const { container } = renderInTheme(
      <Sparkline
        data={points([3, Infinity, 2, NaN])}
        width={200}
        variant="area"
      />
    );
    const paths = [...container.querySelectorAll('path')].map((path) =>
      path.getAttribute('d')
    );

    expect(
      container.querySelectorAll('[data-isolated-points] circle')
    ).toHaveLength(2);
    expect(paths.join(' ')).not.toContain('NaN');
    expect(screen.getByRole('group')).toHaveAccessibleName(
      'Latest 2, lowest 2, highest 3'
    );
  });

  it('says there is no data when no value is a finite number', () => {
    renderInTheme(
      <Sparkline
        data={[NaN, Infinity].map((value, index) => ({
          timestamp: index * 60_000,
          value,
        }))}
      />
    );

    expect(screen.getByRole('img')).toHaveAccessibleName('No data');
  });

  it('draws a single point of the area variant as a bar', () => {
    const { container } = renderInTheme(
      <Sparkline data={data.slice(0, 1)} width={200} variant="area" />
    );

    expect(container.querySelector('.MuiBarChart-element')).toBeInTheDocument();
  });

  it('forwards the ref and passes other props to the root', () => {
    const ref = createRef<HTMLDivElement>();
    renderInTheme(<Sparkline ref={ref} data={data} width={200} id="trend" />);

    expect(ref.current).toBe(screen.getByRole('group'));
    expect(ref.current).toHaveAttribute('id', 'trend');
  });
});
