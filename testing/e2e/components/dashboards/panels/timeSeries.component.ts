import { expect } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import PanelComponent from './panel.component';

type LabelledCanvas = HTMLCanvasElement & { yAxisLabels?: string[] };

export default class TimeSeriesPanel extends PanelComponent {
  private elements = {
    panel: (panelName: string) => this.grafanaIframe().getByTestId(`data-testid Panel header ${panelName}`),
    plotCanvas: (panelName: string) =>
      this.elements.panel(panelName).getByTestId('data-testid panel content').locator('canvas'),
    timeSeriesPanelValues: (panelName: string) =>
      this.grafanaIframe().locator(
        `//section[@data-testid="data-testid Panel header ${panelName}"]//button[contains(@class, "LegendLabel")]//ancestor::tr/td[position() >= 2 and position() <= last()]`,
      ),
  };

  // Empty unless recordYAxisLabels ran before the dashboard opened.
  getYAxisLabels = async (panelName: string) => {
    await this.elements.panel(panelName).scrollIntoViewIfNeeded();

    return this.elements
      .plotCanvas(panelName)
      .evaluateAll((canvases) => canvases.flatMap((c) => (c as LabelledCanvas).yAxisLabels ?? []));
  };

  // uPlot draws axis labels on the canvas, aligning the left Y axis ones right, and clears the whole canvas before each redraw.
  recordYAxisLabels = async () =>
    await this.page.addInitScript(() => {
      const context = CanvasRenderingContext2D.prototype;

      context.fillText = new Proxy(context.fillText, {
        apply: (
          fillText,
          drawing: CanvasRenderingContext2D,
          args: Parameters<CanvasRenderingContext2D['fillText']>,
        ) => {
          if (drawing.textAlign === 'right') {
            ((drawing.canvas as LabelledCanvas).yAxisLabels ??= []).push(String(args[0]));
          }

          Reflect.apply(fillText, drawing, args);
        },
      });
      context.clearRect = new Proxy(context.clearRect, {
        apply: (
          clearRect,
          drawing: CanvasRenderingContext2D,
          args: Parameters<CanvasRenderingContext2D['clearRect']>,
        ) => {
          const [x, y, width, height] = args;

          if (x <= 0 && y <= 0 && width >= drawing.canvas.width && height >= drawing.canvas.height) {
            (drawing.canvas as LabelledCanvas).yAxisLabels = [];
          }

          Reflect.apply(clearRect, drawing, args);
        },
      });
    });

  verifyPanelData = async (panelName: string) => {
    await this.verifyData(this.elements.timeSeriesPanelValues(panelName), panelName);
  };

  verifyYAxisLabelsEvenlySpaced = async (panelName: string, above: number) => {
    await expect(async () => {
      const labels = await this.getYAxisLabels(panelName);
      const ticks = labels
        .map((label) => {
          const [, number, suffix = ''] = /^(-?\d+(?:\.\d+)?)\s*(K|Mil|Bil|Tri)?$/.exec(label.trim()) ?? [];
          const multiplier = { '': 1, Bil: 1e9, K: 1e3, Mil: 1e6, Tri: 1e12 }[
            suffix as '' | 'Bil' | 'K' | 'Mil' | 'Tri'
          ];

          return { label, value: Math.round(Number(number) * multiplier) };
        })
        .sort((a, b) => a.value - b.value);
      const steps = ticks.slice(1).map(({ value }, i) => value - ticks[i].value);
      const axis = `${panelName} Y axis [${labels.join(' | ')}]`;

      expect(ticks.length, `${axis} must have at least three labels`).toBeGreaterThan(2);
      expect(
        ticks.every(({ value }) => Number.isFinite(value)),
        `${axis} must be numbers`,
      ).toBe(true);
      expect(ticks.at(-1)?.value, `${axis} must reach above ${above}`).toBeGreaterThan(above);
      expect(new Set(labels).size, `${axis} must have no repeated label`).toBe(labels.length);
      expect(new Set(steps).size, `${axis} must be evenly spaced: steps ${steps.join(', ')}`).toBe(1);
      expect(
        ticks.some(({ label, value }) => value > above && label.includes('.')),
        `${axis} must show decimals above ${above}`,
      ).toBe(true);
    }).toPass({ timeout: Timeouts.THIRTY_SECONDS });
  };
}
