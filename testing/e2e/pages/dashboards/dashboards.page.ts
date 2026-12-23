import { expect, Locator, test } from '@playwright/test';
import { GrafanaPanel } from '@interfaces/grafanaPanel';
import { GetService } from '@interfaces/inventory';
import { HaPmmAgentConnection } from '@interfaces/ha';
import UrlHelper from '@helpers/url.helper';
import apiEndpoints from '@helpers/apiEndpoints';
import { replaceWildcards } from '@helpers/metrics.helper';
import { Timeouts } from '@helpers/timeouts';
import BasePage, { DropdownName } from '@pages/base.page';
import { ValkeyDashboards, ValkeyDashboardsType } from '@valkey';
import { MysqlDashboards, MysqlDashboardsType } from '@pages/dashboards/mysql';
import { MongoDashboards, MongoDashboardsType } from '@pages/dashboards/mongo';
import { PostgresqlDashboards, PostgresqlDashboardsType } from '@pages/dashboards/postgresql';
import Panels from '@components/dashboards/panels';
import HomeDashboard from '@pages/dashboards/home';
import HaHealthOverviewDashboard from '@pages/dashboards/ha/haHealthOverview';
import InsightDashboards, { InsightDashboardsType } from '@pages/dashboards/insight';
import PmmHealthDashboard from '@pages/dashboards/pmmHealth';
import pmmTest from '@fixtures/pmmTest';
import OperatingSystemDashboards, { OperatingSystemDashboardsType } from '@pages/dashboards/operating-system';

const panelNoDataMarkers = ['None', 'No data', 'NO DATA', 'No Data', 'N/A'];
// A viz legend entry reading "N/A" is a series name — a state timeline maps its
// null state to that text — so it must not count as Grafana's own no-data indicator.
const noDataMarkerXPath =
  '//*[(text()="No data") or (text()="NO DATA") or (text()="N/A") or (text()="-") or (text() = "No Data") or (@data-testid="data-testid Panel data error message")][not(ancestor-or-self::*[starts-with(@data-testid, "data-testid VizLegend series")])]';
const hasKnownNoDataMarker = (panelText: string) =>
  panelNoDataMarkers.some((marker) => panelText.includes(marker)) ||
  panelText
    .split(/\r?\n/)
    .map((line) => line.trim())
    .includes('-');

export default class Dashboards extends BasePage {
  readonly haHealthOverview = new HaHealthOverviewDashboard(this.page, () => this.loadAllPanels());
  readonly home = new HomeDashboard(this.page);
  readonly insight: InsightDashboardsType = InsightDashboards;
  readonly mongo: MongoDashboardsType = MongoDashboards;
  readonly mysql: MysqlDashboardsType = MysqlDashboards;
  readonly os: OperatingSystemDashboardsType = OperatingSystemDashboards;
  readonly pmmHealth = new PmmHealthDashboard();
  readonly postgresql: PostgresqlDashboardsType = PostgresqlDashboards;
  readonly valkey: ValkeyDashboardsType = ValkeyDashboards;
  builders = {
    annotationTagText: (tagValue: string) =>
      this.elements.annotationTooltip.getByText(tagValue, { exact: true }),
    collapseRowByName: (rowName: string) =>
      this.grafanaIframe().locator(
        `//button[@data-testid="data-testid dashboard-row-title-${rowName}" and starts-with(@aria-label, "Collapse row")]`,
      ),
    dashboardTitle: (dashboardName: string) => this.grafanaIframe().getByText(dashboardName),
    expandRowByName: (rowName: string) =>
      this.grafanaIframe().locator(
        `//button[@data-testid="data-testid dashboard-row-title-${rowName}" and starts-with(@aria-label, "Expand row")]`,
      ),
    graphTooltipButton: (buttonName: string) =>
      this.elements.graphTooltip.getByRole('button', { name: buttonName }),
    graphTooltipLink: (linkName: string) => this.elements.graphTooltip.getByRole('link', { name: linkName }),
    legendEntries: (panelName: string) =>
      this.builders.panelContentByExactName(panelName).locator('tbody').getByRole('button'),
    // Third cell of the series row: the Max column of a table legend whose calcs are mean, max, min.
    legendMaxValue: (panelName: string, seriesName: string) =>
      this.grafanaIframe()
        .getByRole('cell')
        .nth(2)
        .within(
          this.builders
            .panelByExactName(panelName)
            .getByRole('row')
            .filter({ has: this.page.getByRole('button', { name: seriesName }) }),
        ),
    legendSeries: (panelName: string, seriesName: string) =>
      this.builders.panelByExactName(panelName).getByTitle(seriesName, { exact: true }),
    legendValue: (panelName: string, seriesName: string, column: 'Max' | 'Mean' | 'Min') =>
      this.builders
        .panelByExactName(panelName)
        .getByRole('row')
        .filter({ has: this.grafanaIframe().getByTitle(seriesName, { exact: true }) })
        .locator(
          `xpath=td[count(ancestor::table//th[normalize-space(.)="${column}"]/preceding-sibling::th) + 1]`,
        ),
    noDataMarkerInPanel: (panelName: string) =>
      this.builders.panelByExactName(panelName).locator(noDataMarkerXPath),
    panelByExactName: (panelName: string) =>
      this.grafanaIframe().getByTestId(`data-testid Panel header ${panelName}`),
    panelByName: (panelName: string) =>
      this.grafanaIframe().locator(`//section[contains(@data-testid, "${panelName}")]`),
    panelCanvasByExactName: (panelName: string) =>
      this.builders.panelContentByExactName(panelName).locator('canvas'),
    panelContentByExactName: (panelName: string) =>
      this.builders.panelByExactName(panelName).getByTestId('data-testid panel content'),
    panelFocusedPointByName: (panelName: string) =>
      this.builders.panelPlotByName(panelName).locator('.u-cursor-pt:not(.u-off)').first(),
    panelHeaderByName: (panelName: string) =>
      this.builders.panelByExactName(panelName).getByTestId('header-container'),
    panelInfoIconByName: (panelName: string) =>
      this.builders.panelHeaderByName(panelName).getByTestId('icon-info-circle'),
    panelLegendHeaders: (panelName: string) => this.builders.panelByExactName(panelName).locator('table th'),
    panelLegendRow: (panelName: string, seriesName: string) =>
      this.builders
        .panelByExactName(panelName)
        .getByTitle(seriesName, { exact: true })
        .locator('xpath=ancestor::tr'),
    panelLegendSeries: (panelName: string) =>
      this.builders.panelByExactName(panelName).locator('button[class*="LegendLabel"]'),
    panelLegendSeriesByName: (panelName: string, seriesName: string) =>
      this.builders.panelLegendSeries(panelName).getByText(seriesName, { exact: true }),
    panelLegendSeriesIcon: (panelName: string, seriesName: string) =>
      this.builders
        .panelByExactName(panelName)
        .getByRole('row')
        .filter({ has: this.page.getByRole('button', { exact: true, name: seriesName }) })
        .getByTestId('series-icon'),
    panelLegendSeriesNames: (panelName: string) =>
      this.builders.panelByExactName(panelName).locator('table tbody tr td:first-child'),
    panelMenuIconByName: (panelName: string) => this.builders.panelHeaderByName(panelName).getByTitle('menu'),
    panelMenuItemByName: (menuItemName: string) =>
      this.grafanaIframe().getByTestId(`data-testid Panel menu item ${menuItemName}`),
    panelPlotByName: (panelName: string) =>
      this.builders.panelContentByExactName(panelName).locator('.u-over'),
    panelStatus: (panelName: string, status: 'error' | 'warning') =>
      this.builders.panelByExactName(panelName).getByTestId(`data-testid Panel status ${status}`),
    removeAdHocFilter: (key: string) =>
      this.grafanaIframe().getByRole('button', { name: `Remove filter with key ${key}` }),
    removeSelectedVariableValue: (variableName: DropdownName) =>
      this.grafanaIframe()
        .getByTestId('data-testid template variable')
        .filter({ hasText: variableName })
        .getByRole('button', { name: 'Remove' }),
    rowTitle: (rowName: string) =>
      this.grafanaIframe().getByTestId(`data-testid dashboard-row-title-${rowName}`),
    selectedVariableValues: (dropDownName: string) =>
      this.grafanaIframe()
        .getByTestId('data-testid template variable')
        .filter({ hasText: dropDownName })
        .locator('[class*="multi-value-container"], [class*="singleValue"]'),
    statValue: (panelName: string) => this.builders.panelContentByExactName(panelName).getByText(/^\d+$/),
    tableCell: (panelName: string, rowIndex: number, columnIndex: number) =>
      this.builders
        .tableRows(panelName)
        .nth(rowIndex)
        .locator(`[role="gridcell"][aria-colindex="${columnIndex + 1}"]`),
    tableCellByText: (panelName: string, text: string) =>
      this.builders.panelContentByExactName(panelName).getByRole('gridcell', { exact: true, name: text }),
    tableCellFilterActions: (panelName: string, rowIndex: number, columnIndex: number) =>
      this.builders
        .tableCell(panelName, rowIndex, columnIndex)
        .getByRole('button', { name: /^Filter (for|out) value$/ }),
    tableCellFilterForValue: (panelName: string, rowIndex: number, columnIndex: number) =>
      this.builders
        .tableCell(panelName, rowIndex, columnIndex)
        .getByRole('button', { name: 'Filter for value' }),
    tableCellLink: (panelName: string, rowIndex: number, columnIndex: number) =>
      this.builders.tableCell(panelName, rowIndex, columnIndex).getByRole('link'),
    tableColumnFilter: (panelName: string, columnName: string) =>
      this.builders
        .panelContentByExactName(panelName)
        .getByRole('button', { exact: true, name: `Filter ${columnName}` }),
    tableColumnHeaders: (panelName: string) =>
      this.builders.panelContentByExactName(panelName).getByRole('columnheader'),
    tableFilterValue: (value: string) => this.elements.tableFilterPopup.getByText(value, { exact: true }),
    tableLink: (panelName: string, linkText: string) =>
      this.builders.panelContentByExactName(panelName).getByRole('link', { exact: true, name: linkText }),
    tablePageButton: (panelName: string, buttonName: string) =>
      this.builders.panelContentByExactName(panelName).getByRole('button', { exact: true, name: buttonName }),
    tableRow: (panelName: string, rowText: string) =>
      this.builders.tableRows(panelName).filter({ hasText: rowText }),
    tableRowCell: (panelName: string, rowText: string, columnIndex: number) =>
      this.builders
        .tableRow(panelName, rowText)
        .locator(`[role="gridcell"][aria-colindex="${columnIndex + 1}"]`),
    tableRows: (panelName: string) =>
      this.builders.panelContentByExactName(panelName).locator('[role="row"]:has([role="gridcell"])'),
    templateVariableCombobox: (variableName: DropdownName) =>
      this.grafanaIframe()
        .getByTestId('data-testid template variable')
        .filter({ hasText: variableName })
        .getByRole('combobox'),
    textInDashboard: (text: string) => this.grafanaIframe().getByText(text, { exact: true }),
  };
  buttons = {
    imageRendererDownloadImage: this.grafanaIframe().getByRole('button', { name: 'Download image' }),
    imageRendererGenerateImage: this.grafanaIframe().getByRole('button', { name: 'Generate image' }),
    tableFilterClear: this.grafanaIframe()
      .getByTestId('data-testid tablenf filter container')
      .getByRole('button', { name: 'Clear filter' }),
    tableFilterOk: this.grafanaIframe()
      .getByTestId('data-testid tablenf filter container')
      .getByRole('button', { name: 'Ok' }),
  };
  elements = {
    annotationMarkers: this.grafanaIframe().getByTestId('data-testid annotation-marker'),
    // The open tooltip's own test id, distinct from the marker's (AnnotationMarker2.tsx).
    annotationTooltip: this.grafanaIframe().getByTestId('annotation-marker'),
    collapseRow: this.grafanaIframe().getByLabel('Collapse row'),
    expandRow: this.grafanaIframe().getByLabel('Expand row'),
    graphTooltip: this.grafanaIframe().locator('div:has(> [data-testid="data-testid viz-tooltip-wrapper"])'),
    gridItems: this.grafanaIframe().locator('.react-grid-item'),
    imageRendererPluginInfo: this.grafanaIframe().getByTestId('data-testid Alert info'),
    imageRendererPluginLink: this.grafanaIframe().getByTestId('data-testid Alert info').getByRole('link'),
    loadingBar: this.grafanaIframe().getByLabel('Panel loading bar'),
    loadingIndicator: this.grafanaIframe().getByLabel('data-testid Loading indicator', { exact: true }),
    loadingText: this.grafanaIframe().getByText('Loading plugin panel...', { exact: true }),
    noDataPanel: this.page.locator(noDataMarkerXPath),
    noDataPanelName: this.grafanaIframe().locator(`${noDataMarkerXPath}//ancestor::section//h2`),
    panelHeaders: this.grafanaIframe().getByTestId('header-container'),
    panelName: this.grafanaIframe().locator('//section[contains(@data-testid, "Panel header")]//h2'),
    qanGrid: this.grafanaIframe().locator('.query-analytics-grid'),
    qanTableLoading: this.grafanaIframe().getByTestId('table-loading'),
    refreshButton: this.grafanaIframe().getByLabel('Refresh', { exact: true }),
    renderedImage: this.grafanaIframe().locator('[aria-label="Generated image preview"]'),
    rowTitles: this.grafanaIframe().locator('[data-testid^="data-testid dashboard-row-title-"]'),
    slowQueriesCount: this.builders.panelContentByExactName('Slow queries').getByText(/^\d+$/),
    summaryFingerprint: this.grafanaIframe().getByTestId('pt-summary-fingerprint'),
    summaryPanelText: this.grafanaIframe().locator(
      '//pre[@data-testid="pt-summary-fingerprint" and contains(text(), "Summary Report")]',
    ),
    tableFilterPopup: this.grafanaIframe().getByTestId('data-testid tablenf filter container'),
    timePickerOpenButton: this.grafanaIframe().getByTestId('data-testid TimePicker Open Button'),
    tooltip: this.grafanaIframe().getByTestId('data-testid tooltip'),
    variableOptions: this.grafanaIframe().getByTestId('data-testid Select option'),
  };
  inputs = {};
  messages = {
    errorAlert: this.grafanaIframe().getByTestId('data-testid Alert error'),
  };

  readonly panels = () => Panels(this.page);

  clearTableColumnFilter = async (panelName: string, columnName: string) => {
    await this.builders.tableColumnFilter(panelName, columnName).click();
    await this.buttons.tableFilterClear.click();
    await expect(this.elements.tableFilterPopup).toBeHidden();
  };

  collapseAllRows = async () => {
    await this.waitForDashboardToLoad();

    let retries = 0;

    while ((await this.elements.collapseRow.count()) > 0) {
      if (retries++ > 10) throw new Error('Collapsing of all rows was not successful');

      for (const element of await this.elements.collapseRow.all()) {
        try {
          await element.click({ timeout: Timeouts.ONE_SECOND });
        } catch {
          /* ignored */
        }
      }
    }
  };

  collapseRow = async (rowName: string) => {
    await this.changeRow(
      this.builders.collapseRowByName(rowName),
      `Collapsing of row: ${rowName} was not successful`,
    );
  };

  collectTextsAcrossGridItems = async (locator: Locator): Promise<string[]> => {
    const getScrollTop = (el: Element) => el.ownerDocument.scrollingElement?.scrollTop ?? 0;
    const collected = new Set<string>();
    const collect = async () =>
      (await locator.allTextContents()).forEach((text) => collected.add(text.trim()));
    const itemCount = await this.elements.gridItems.count();

    await collect();

    for (let i = 0; i < itemCount; i++) {
      const item = this.elements.gridItems.nth(i);
      const previousScrollTop = await item.evaluate(getScrollTop);

      await item.scrollIntoViewIfNeeded();

      if ((await item.evaluate(getScrollTop)) !== previousScrollTop) {
        //eslint-disable-next-line playwright/no-wait-for-timeout -- virtualized panels need time to mount after scrolling
        await this.page.waitForTimeout(Timeouts.HALF_SECOND);
      }

      await collect();
    }

    return Array.from(collected);
  };

  collectTextsAcrossScroll = async (locator: Locator): Promise<string[]> => {
    const collected = new Set<string>();
    const collect = async () =>
      (await locator.allTextContents()).forEach((text) => collected.add(text.trim()));
    const anchor = this.elements.gridItems.first();
    const step = async () =>
      anchor.evaluate((el) => {
        const scroller = el.ownerDocument.scrollingElement;

        if (!scroller) return true;

        const before = scroller.scrollTop;

        scroller.scrollTop = before + scroller.clientHeight / 2;

        return scroller.scrollTop === before;
      });

    await anchor.evaluate((el) => el.ownerDocument.scrollingElement?.scrollTo({ top: 0 }));
    //eslint-disable-next-line playwright/no-wait-for-timeout -- virtualized panels need time to mount after scrolling
    await this.page.waitForTimeout(Timeouts.HALF_SECOND);
    await collect();

    for (let done = false; !done;) {
      done = await step();
      //eslint-disable-next-line playwright/no-wait-for-timeout -- virtualized panels need time to mount after scrolling
      await this.page.waitForTimeout(Timeouts.HALF_SECOND);
      await collect();
    }

    return Array.from(collected);
  };

  expandRow = async (rowName: string) => {
    await this.changeRow(
      this.builders.expandRowByName(rowName),
      `Expanding of row: ${rowName} was not successful`,
    );
  };

  filterTableColumn = async (panelName: string, columnName: string, value: string) => {
    await this.builders.tableColumnFilter(panelName, columnName).click();
    await this.builders.tableFilterValue(value).click();
    await this.buttons.tableFilterOk.click();
    await expect(this.elements.tableFilterPopup).toBeHidden();
  };

  getAllTableRowsAfterRefresh = async (panelName: string): Promise<Record<string, string>[]> => {
    await this.builders.panelByExactName(panelName).scrollIntoViewIfNeeded();

    const rows = await this.getTableRowsAfterRefresh(panelName);
    const firstRow = this.builders.tableRows(panelName).first();
    const nextPageButton = this.builders.tablePageButton(panelName, 'next page');

    if (rows.length === 0 || (await nextPageButton.count()) === 0) return rows;

    const firstPageRow = (await firstRow.textContent()) ?? '';
    const firstPageCount = rows.length;

    while (await nextPageButton.isEnabled()) {
      const previousPageRow = (await firstRow.textContent()) ?? '';

      await nextPageButton.click();
      await expect(firstRow).not.toHaveText(previousPageRow);
      rows.push(...(await this.getTableRows(panelName)));
    }

    if (rows.length > firstPageCount) {
      await this.builders.tablePageButton(panelName, '1').click();
      await expect(firstRow).toHaveText(firstPageRow);
    }

    return rows;
  };

  // Bars are drawn on a canvas, so each is read from its tooltip just right of the value axis, where every bar starts.
  getBarChartBarsAfterRefresh = async (panelName: string): Promise<Record<string, string>[]> => {
    await this.refreshPanels();
    await this.builders.panelByExactName(panelName).scrollIntoViewIfNeeded();

    const plot = this.builders.panelPlotByName(panelName);
    const box = (await plot.count()) > 0 ? await plot.boundingBox() : null;
    const bars: Record<string, string>[] = [];

    if (!box) return bars;

    for (let y = 1; y < box.height; y += 10) {
      await this.page.mouse.move(0, 0);
      await this.elements.graphTooltip.waitFor({ state: 'hidden' });
      await plot.hover({ position: { x: 4, y } });

      const lines = (
        await this.elements.graphTooltip.innerText({ timeout: Timeouts.HALF_SECOND }).catch(() => '')
      )
        .split('\n')
        .map((line) => line.trim())
        .filter(Boolean);

      if (lines.length === 0) continue;

      const bar = Object.fromEntries(
        lines.flatMap((line, index) => (index % 2 === 0 ? [[line, lines[index + 1] ?? '']] : [])),
      );

      if (JSON.stringify(bar) !== JSON.stringify(bars.at(-1))) bars.push(bar);
    }

    await this.page.mouse.move(0, 0);

    return bars;
  };

  getFeatureCompatibilityVersion = async () =>
    parseFloat(
      await this.builders
        .panelContentByExactName('Feature Compatibility Version')
        .innerText({ timeout: Timeouts.THIRTY_SECONDS }),
    );

  // Reads a legend calc such as "2.18K ops/s" as a number, scaled by its SI prefix.
  getLegendCalc = async (panelName: string, seriesName: string, calc = 'Mean'): Promise<number> => {
    const headers = (await this.builders.panelLegendHeaders(panelName).allTextContents()).map((text) =>
      text.trim(),
    );
    const column = headers.indexOf(calc);

    if (column < 0) throw new Error(`${panelName} legend has no ${calc} column: ${headers.join(', ')}`);

    const text =
      (await this.builders.panelLegendRow(panelName, seriesName).locator('td').nth(column).textContent()) ??
      '';
    const [, value, prefix = ''] = /([\d.]+)\s*([KMBT]?)/.exec(text) ?? [];

    if (value === undefined) throw new Error(`${panelName} ${seriesName} ${calc} is not a number: "${text}"`);

    return (
      parseFloat(value) * { '': 1, B: 1e9, K: 1e3, M: 1e6, T: 1e12 }[prefix as '' | 'B' | 'K' | 'M' | 'T']
    );
  };

  getLegendMaxSeconds = async (panelName: string, seriesName: string) => {
    const cell = this.builders.legendMaxValue(panelName, seriesName);

    if (!(await cell.isVisible())) return NaN;

    const seconds = /^(\d+(?:\.\d+)?) s$/.exec(
      (await cell.innerText({ timeout: Timeouts.FIVE_SECONDS })).trim(),
    );

    return seconds ? Number(seconds[1]) : NaN;
  };

  getLegendNumber = async (panelName: string, seriesName: string, column: 'Max' | 'Mean' | 'Min') =>
    parseFloat(await this.builders.legendValue(panelName, seriesName, column).innerText());

  // Median canvas row of the pixels drawn in a series' legend colour: a smaller value is higher on the graph.
  getSeriesMedianY = async (panelName: string, seriesName: string): Promise<number> => {
    const color = await this.builders
      .panelLegendSeriesIcon(panelName, seriesName)
      .evaluate((icon) => getComputedStyle(icon).backgroundColor);

    return this.builders
      .panelCanvasByExactName(panelName)
      .first()
      .evaluate((canvas: HTMLCanvasElement, rgb) => {
        const [red, green, blue] = (rgb.match(/\d+/g) ?? []).map(Number);
        const context = canvas.getContext('2d');

        if (!context) return Number.NaN;

        const { data } = context.getImageData(0, 0, canvas.width, canvas.height);
        const rows: number[] = [];

        for (let i = 0; i < data.length; i += 4) {
          if (
            Math.abs(data[i] - red) <= 8 &&
            Math.abs(data[i + 1] - green) <= 8 &&
            Math.abs(data[i + 2] - blue) <= 8
          ) {
            rows.push(Math.floor(i / 4 / canvas.width));
          }
        }

        return rows.length > 0 ? rows[Math.floor(rows.length / 2)] : Number.NaN;
      }, color);
  };

  getStatColor = async (panelName: string): Promise<'green' | 'orange' | 'red'> => {
    const background = await this.builders
      .panelContentByExactName(panelName)
      .locator('[style*="background"]')
      .first()
      .evaluate((el) => getComputedStyle(el).backgroundImage);
    const color = /rgba?\((\d+), (\d+)/.exec(background);

    if (!color) throw new Error(`${panelName} has no background color: ${background}`);

    const [red, green] = [Number(color[1]), Number(color[2])];

    if (green > red) return 'green';

    return green >= 100 ? 'orange' : 'red';
  };

  getTableRows = async (panelName: string): Promise<Record<string, string>[]> => {
    const headers = await this.builders
      .panelContentByExactName(panelName)
      .getByRole('columnheader')
      .allInnerTexts();
    const rows = await this.builders.tableRows(panelName).all();

    return Promise.all(
      rows.map(async (row) => {
        const cells = await row.getByRole('gridcell').allInnerTexts();

        return Object.fromEntries(
          headers.map((header, index) => [header.trim(), cells[index]?.trim() ?? '']),
        );
      }),
    );
  };

  getTableRowsAfterRefresh = async (panelName: string): Promise<Record<string, string>[]> => {
    await this.refreshPanels();

    return this.getTableRows(panelName);
  };

  hoverAnnotationMarker = async (annotationTitle: string, timeout: Timeouts = Timeouts.TWO_MINUTES) => {
    // Markers are unlabelled, so the tooltip is the only way to tell them apart.
    // API annotations render `title (Service Name: x. Node Name: y)`, CLI ones the bare title.
    const tooltipTitle = this.elements.annotationTooltip
      .getByText(annotationTitle, { exact: true })
      .or(this.elements.annotationTooltip.getByText(`${annotationTitle} (`));
    const deadline = Date.now() + timeout;

    await pmmTest.step(`Hover the annotation marker for "${annotationTitle}"`, async () => {
      await this.elements.annotationMarkers.first().waitFor({ state: 'visible', timeout });

      while (Date.now() < deadline) {
        for (let i = 0; i < (await this.elements.annotationMarkers.count()); i++) {
          if (Date.now() >= deadline) break;

          try {
            // Overlapping markers cover each other, so some cannot be hovered.
            await this.elements.annotationMarkers.nth(i).hover({ timeout: Timeouts.THREE_SECONDS });
            await tooltipTitle.waitFor({ state: 'visible', timeout: Timeouts.TWO_SECONDS });

            return;
          } catch {
            continue;
          }
        }
      }

      throw new Error(
        `No annotation marker on ${this.page.url()} showed an annotation titled "${annotationTitle}"`,
      );
    });
  };

  loadAllPanels = async () => {
    await this.waitForDashboardToLoad();

    const expectPanel = expect.configure({ timeout: Timeouts.ONE_MINUTE });

    // Expand rows if present and wait for content in each item.
    await test.step('Expand rows and load panel content', async () => {
      for (let i = 0; i < (await this.elements.gridItems.count()); i++) {
        const item = this.elements.gridItems.nth(i);

        await item.scrollIntoViewIfNeeded();
        await expectPanel(item.locator(':scope > *')).not.toHaveCount(0);

        const expandButton = item.getByLabel('Expand row');

        if (await expandButton.isVisible()) {
          await expandButton.click();
          await expectPanel(expandButton).toBeHidden();
        }
      }
    });

    // Confirms that there are no remaining loading bars.
    await test.step('Wait for loading to finish', async () => {
      await expectPanel(this.elements.loadingBar).toHaveCount(0);
    });

    if (this.page.url().includes('/pmm-qan/')) {
      await test.step('Wait for QAN stats to finish loading', async () => {
        await expectPanel(this.elements.qanGrid).toBeVisible();
        await expectPanel(this.elements.qanTableLoading).toHaveCount(0);
      });
    }
  };

  // The data link opens a new tab, but this page object drives `page`, so the tab's URL is reopened there.
  openGraphTooltipLink = async (linkName: string, expectedUrl: RegExp) => {
    await pmmTest.step(`Open ${linkName} from the graph tooltip`, async () => {
      const popupPromise = this.page.waitForEvent('popup');

      await this.builders.graphTooltipLink(linkName).click();

      const popup = await popupPromise;

      await popup.waitForURL(expectedUrl, { timeout: Timeouts.THIRTY_SECONDS });

      const url = popup.url();

      await popup.close();
      await this.page.goto(url);
    });
  };

  openPanelMenu = async (panelName: string) => {
    await pmmTest.step(`Open ${panelName} panel menu`, async () => {
      await this.builders.panelByName(panelName).scrollIntoViewIfNeeded();
      await this.builders.panelHeaderByName(panelName).hover();
      await this.builders.panelMenuIconByName(panelName).click();
    });
  };

  openPanelShareLink = async (panelName: string) => {
    await this.openPanelMenu(panelName);

    await pmmTest.step(`Hover over Share and click on Share link menu item`, async () => {
      await this.builders.panelMenuItemByName('Share').hover();
      await this.builders.panelMenuItemByName('Share link').click();
    });
  };

  // A collapsed Service Summary row starts its summary only when expanded; the status is that request's.
  openServiceSummary = async (url: string, serviceId: string) => {
    await this.page.goto(url);
    await this.waitForDashboardToLoad();

    const summary = this.page.waitForResponse(
      (response) =>
        response.url().endsWith(apiEndpoints.actions.startServiceAction) &&
        (response.request().postData() ?? '').includes(`"service_id":"${serviceId}"`),
      { timeout: Timeouts.THIRTY_SECONDS },
    );

    await this.expandRow('Service Summary');

    return (await summary).status();
  };

  // System Summary first queries the default node, pmm-server, until a refresh (PMM-9884); the status is the refresh's.
  openSystemSummary = async (url: string, nodeId: string) => {
    await this.page.goto(url);
    await this.waitForDashboardToLoad();
    await this.builders.panelByExactName('System Summary').scrollIntoViewIfNeeded();

    const summary = this.page.waitForResponse(
      (response) =>
        response.url().endsWith(apiEndpoints.actions.startNodeAction) &&
        (response.request().postData() ?? '').includes(`"node_id":"${nodeId}"`),
      { timeout: Timeouts.THIRTY_SECONDS },
    );

    await this.elements.refreshButton.click();

    return (await summary).status();
  };

  // Grafana pins a graph tooltip only on a click right at a series point (closestSeriesIdx in
  // TooltipPlugin2): hover up the plot until uPlot draws the point, then click on the point.
  // A series that started minutes ago has points only near the right edge, where a point at zero can
  // sit under an annotation marker that takes the click, so each column is tried until the tooltip pins.
  pinGraphTooltip = async (panelName: string) => {
    await pmmTest.step(`Pin the ${panelName} graph tooltip`, async () => {
      const plot = this.builders.panelPlotByName(panelName);
      const focusedPoint = this.builders.panelFocusedPointByName(panelName);
      const closeButton = this.builders.graphTooltipButton('Close');

      await plot.scrollIntoViewIfNeeded();

      const plotBox = await plot.boundingBox();

      if (!plotBox) throw new Error(`${panelName} graph is not rendered`);

      for (const column of [0.9, 0.98, 0.75, 0.5]) {
        await this.page.mouse.move(0, 0);

        for (let y = plotBox.height - 1; y > 0 && !(await focusedPoint.isVisible()); y -= 5) {
          await plot.hover({ position: { x: plotBox.width * column, y } });
        }

        const pointBox = (await focusedPoint.isVisible()) ? await focusedPoint.boundingBox() : null;

        if (!pointBox) continue;

        // A point at zero is centred on the plot's bottom edge, where the x axis would take the click.
        await plot.click({
          position: {
            x: pointBox.x + pointBox.width / 2 - plotBox.x,
            y: Math.min(pointBox.y + pointBox.height / 2 - plotBox.y, plotBox.height - 1),
          },
        });

        try {
          await closeButton.waitFor({ state: 'visible', timeout: Timeouts.TWO_SECONDS });

          return;
        } catch {
          await this.page.keyboard.press('Escape');
        }
      }

      throw new Error(`${panelName} graph tooltip did not pin at any series point`);
    });
  };

  // The previous values stay rendered until the loading bar shows, so wait for the refresh's own query.
  refreshPanels = async () => {
    const queried = this.page.waitForResponse(
      (response) =>
        response.url().includes(apiEndpoints.grafana.dsQuery) && response.request().method() === 'POST',
      { timeout: Timeouts.THIRTY_SECONDS },
    );

    await this.elements.refreshButton.click();
    await queried;
    await expect(this.elements.loadingBar).toHaveCount(0, { timeout: Timeouts.THIRTY_SECONDS });
  };

  renderImageForPanel = async (panelName: string) => {
    await this.openPanelShareLink(panelName);

    await pmmTest.step('Click on generate image button and verify that image is rendered', async () => {
      await this.buttons.imageRendererGenerateImage.click();
      await expect(this.buttons.imageRendererGenerateImage).toBeEnabled({ timeout: Timeouts.THIRTY_SECONDS });
      await expect(this.elements.renderedImage).toBeVisible({
        timeout: Timeouts.THIRTY_SECONDS,
      });
    });
  };

  unselectVariableValue = async (variableName: DropdownName) => {
    await this.builders.removeSelectedVariableValue(variableName).click({ timeout: Timeouts.TEN_SECONDS });
    await this.page.keyboard.press('Escape');
    await expect(this.builders.templateVariableCombobox(variableName)).toHaveAttribute(
      'aria-expanded',
      'false',
    );
  };

  verifyAllPanelsHaveData = async (noDataMetrics: string[], timeout: Timeouts = Timeouts.ONE_MINUTE) => {
    await this.loadAllPanels();

    const expectedNoDataMetrics = noDataMetrics.map((metric) => metric.trim());
    let missingMetrics: string[];
    const deadline = Date.now() + timeout;

    for (;;) {
      const noDataPanels = await this.collectTextsAcrossGridItems(this.elements.noDataPanelName);

      missingMetrics = noDataPanels.filter((metric) => !expectedNoDataMetrics.includes(metric));

      if (missingMetrics.length == 0 || Date.now() >= deadline) break;

      //eslint-disable-next-line playwright/no-wait-for-timeout -- TODO: improve with better wait
      await this.page.waitForTimeout(Timeouts.THIRTY_SECONDS);
      await this.page.reload();
      await this.loadAllPanels();
    }

    expect.soft(missingMetrics, `Metrics without data are: ${missingMetrics}`).toHaveLength(0);
  };

  verifyAllTableRowsAfterRefresh = async (panelName: string, expected: unknown, timeout: Timeouts) => {
    await expect(async () => {
      expect(await this.getAllTableRowsAfterRefresh(panelName)).toEqual(expected);
    }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout });
  };

  /** The leader serves the UI and reaches only the pmm-agents connected to it; any other shows a refusal naming both. */
  verifyBarChartBarsAfterRefresh = async (
    panelName: string,
    expected: Record<string, string>[],
    timeout: Timeouts,
  ) => {
    await expect(async () => {
      expect(await this.getBarChartBarsAfterRefresh(panelName)).toEqual(expected);
    }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout });
  };

  verifyHaSystemSummaries = async (leader: string, connections: HaPmmAgentConnection[]) => {
    const { systemSummaryReport, url } = this.os.nodeSummary;

    for (const { hostname, nodeId, nodeName, pmmAgentId, replica } of connections) {
      const nodeUrl = new UrlHelper().buildUrlWithParameters(url, { from: 'now-5m', nodeName, to: 'now' });
      const [status, texts] =
        replica === leader
          ? [200, [systemSummaryReport.heading, systemSummaryReport.hostname(hostname)]]
          : [400, [systemSummaryReport.replicaRefusal(pmmAgentId, replica, leader)]];

      await pmmTest.step(
        `Verify the System Summary of "${nodeName}", connected to "${replica}"`,
        async () => {
          expect(
            await this.openSystemSummary(nodeUrl, nodeId),
            `${apiEndpoints.actions.startNodeAction} status`,
          ).toEqual(status);

          for (const text of texts) {
            await expect(this.elements.summaryFingerprint).toContainText(text, {
              timeout: Timeouts.ONE_MINUTE,
            });
          }
        },
      );
    }
  };

  verifyLegendCalcIsSum = async (
    panelName: string,
    addendPanelNames: string[],
    seriesName: string,
    tolerance = 0.05,
    calc = 'Mean',
  ) => {
    await pmmTest.step(
      `Verify the ${panelName} ${calc} of ${seriesName} is about ${addendPanelNames.join(' plus ')}`,
      async () => {
        const total = await this.getLegendCalc(panelName, seriesName, calc);
        const addends: number[] = [];

        for (const addendPanelName of addendPanelNames) {
          addends.push(await this.getLegendCalc(addendPanelName, seriesName, calc));
        }

        const sum = addends.reduce((accumulator, addend) => accumulator + addend, 0);

        expect(total, `${panelName} ${calc} of ${seriesName}`).toBeGreaterThan(0);
        expect(
          Math.abs(total - sum),
          `${panelName} ${calc} ${total} vs ${addendPanelNames.map((name, i) => `${name} ${addends[i]}`).join(' + ')}`,
        ).toBeLessThanOrEqual(total * tolerance);
      },
    );
  };

  // Legend rows follow the Mean sort, so compare the series as a set. Grafana re-queries only panels
  // in view after a variable change, so a panel scrolled away keeps its old legend.
  verifyLegendSeries = async (panelName: string, expectedSeries: string[]) => {
    await this.builders.panelByExactName(panelName).scrollIntoViewIfNeeded();
    await expect
      .poll(
        async () =>
          (await this.builders.panelLegendSeriesNames(panelName).allTextContents())
            .map((text) => text.trim())
            .sort(),
        { message: `${panelName} legend series`, timeout: Timeouts.THIRTY_SECONDS },
      )
      .toEqual([...expectedSeries].sort());
  };

  verifyMetricsPresent = async (
    expectedMetrics: GrafanaPanel[],
    serviceList?: GetService[],
    partialMatch = false,
  ) => {
    expectedMetrics = serviceList ? replaceWildcards(expectedMetrics, serviceList) : expectedMetrics;

    const expectedMetricsNames = expectedMetrics.map((metric) => metric.name.trim());

    await this.loadAllPanels();

    let missingMetrics = expectedMetricsNames;

    for (let sweep = 0; sweep < 3 && missingMetrics.length > 0; sweep++) {
      const availableMetrics = await this.collectTextsAcrossScroll(this.elements.panelName);

      missingMetrics = missingMetrics.filter((metric) =>
        partialMatch
          ? !availableMetrics.some((available) => available.includes(metric))
          : !availableMetrics.includes(metric),
      );
    }

    expect.soft(missingMetrics, `Missing dashboard panels: ${missingMetrics.join(', ')}`).toHaveLength(0);
  };

  verifyNamedPanelsHaveData = async (panelNames: string[]) => {
    await this.loadAllPanels();

    for (const panelName of panelNames) {
      const panelText = await this.builders.panelByName(panelName).innerText();

      expect(hasKnownNoDataMarker(panelText), `Panel ${panelName} should contain real data`).toBeFalsy();
    }
  };

  verifyNoDataPanelsAtMost = async (
    url: string,
    maxNoDataPanels: number,
    timeout = Timeouts.FIVE_MINUTES,
    loadPanels = this.loadAllPanels,
  ) => {
    await expect
      .poll(
        async () => {
          await this.page.goto(url);
          await loadPanels();

          return this.elements.noDataPanelName.count();
        },
        {
          intervals: [Timeouts.TEN_SECONDS],
          message: `${url} should show at most ${maxNoDataPanels} panels without data`,
          timeout,
        },
      )
      .toBeLessThanOrEqual(maxNoDataPanels);
  };

  verifyPanelHasDataAfterRefresh = async (panelName: string, timeout: Timeouts) => {
    await expect(this.builders.panelByExactName(panelName)).toBeVisible({
      timeout: Timeouts.FIFTEEN_SECONDS,
    });
    await expect(async () => {
      await this.builders.panelByExactName(panelName).scrollIntoViewIfNeeded();
      await this.elements.refreshButton.click();
      await expect(this.builders.noDataMarkerInPanel(panelName)).toHaveCount(0, {
        timeout: Timeouts.FIVE_SECONDS,
      });
      await expect(this.builders.panelCanvasByExactName(panelName)).not.toHaveCount(0, {
        timeout: Timeouts.FIVE_SECONDS,
      });
    }).toPass({ timeout });
  };

  verifyPanelsDisplayed = async (panelNames: string[]) => {
    await expect
      .poll(async () => this.collectTextsAcrossScroll(this.elements.panelName), {
        message: `Dashboard panels should include ${panelNames.join(', ')}`,
        timeout: Timeouts.ONE_MINUTE,
      })
      .toEqual(expect.arrayContaining(panelNames));
  };

  verifyPanelsShowNoRealDataMarkers = async (panelNames: string[]) => {
    await this.loadAllPanels();

    for (const panelName of panelNames) {
      const panel = this.grafanaIframe().getByRole('region', { exact: true, name: panelName });

      await expect
        .poll(async () => hasKnownNoDataMarker(await panel.innerText()), {
          message: `Panel ${panelName} should show a no-data marker`,
          timeout: Timeouts.THIRTY_SECONDS,
        })
        .toBeTruthy();
    }
  };

  verifyPanelsWithDataInViewAtMost = async (url: string, maxPanelsWithData: number) => {
    await this.page.goto(url);
    await this.waitForPanelsInView();
    await expect
      .poll(
        async () => (await this.elements.panelName.count()) - (await this.elements.noDataPanelName.count()),
        {
          message: `${url} should show at most ${maxPanelsWithData} panels with data`,
          timeout: Timeouts.THIRTY_SECONDS,
        },
      )
      .toBeLessThanOrEqual(maxPanelsWithData);
  };

  verifyPanelTextAfterRefresh = async (panelName: string, expected: string | RegExp, timeout: Timeouts) => {
    const panelContent = this.builders.panelContentByExactName(panelName);

    await expect(panelContent).toBeVisible({ timeout: Timeouts.FIFTEEN_SECONDS });
    await expect(async () => {
      await panelContent.scrollIntoViewIfNeeded();
      await this.elements.refreshButton.click();
      await expect(panelContent).toHaveText(expected, { timeout: Timeouts.FIVE_SECONDS });
    }).toPass({ timeout });
  };

  verifyPanelValues = async (panels: GrafanaPanel[], serviceList?: GetService[]) => {
    await this.loadAllPanels();
    await this.verifyPanelValuesInView(panels, serviceList);
  };

  // No loadAllPanels() here: it expands every collapsed row, which breaks a row-by-row walk.
  verifyPanelValuesInView = async (panels: GrafanaPanel[], serviceList?: GetService[]) => {
    const panelList = serviceList ? replaceWildcards(panels, serviceList) : panels;

    for (const panel of panelList) {
      switch (panel.type) {
        case 'timeSeries':
          await this.panels().timeSeries.verifyPanelData(panel.name);
          break;
        case 'stat':
          await this.panels().stat.verifyPanelData(panel.name);
          break;
        case 'gauge':
          await this.panels().gauge.verifyPanelData(panel.name);
          break;
        case 'barGauge':
          await this.panels().barGauge.verifyPanelData(panel.name);
          break;
        case 'barTime':
          await this.panels().barTime.verifyPanelData(panel.name);
          break;
        case 'polyStat':
          await this.panels().polyStat.verifyPanelData(panel.name);
          break;
        case 'table':
          await this.panels().table.verifyPanelData(panel.name);
          break;
        case 'text':
          await this.panels().text.verifyPanelData(panel.name);
          break;
        case 'stateTime':
          await this.panels().stateTime.verifyPanelData(panel.name);
          break;
        case 'singleStateTime':
          await this.panels().singleStateTime.verifyPanelData(panel.name);
          break;
        case 'summary':
          await this.elements.summaryPanelText.waitFor({ state: 'visible', timeout: Timeouts.TEN_SECONDS });
          break;
        case 'unknown':
        case 'empty':
          break;
        default:
          throw new Error(`Unsupported panel: ${panel.name}`);
      }
    }
  };

  verifyPinnedGraphTooltip = async (expectedTexts: (RegExp | string)[], linkNames: string[] = []) => {
    await pmmTest.step('Verify the pinned graph tooltip', async () => {
      await expect(this.elements.graphTooltip).toBeVisible();

      for (const text of expectedTexts) {
        await expect(this.elements.graphTooltip).toContainText(text);
      }

      for (const linkName of linkNames) {
        await expect(this.builders.graphTooltipLink(linkName)).toBeVisible();
      }

      await expect(this.builders.graphTooltipButton('Add annotation')).toBeVisible();
      await expect(this.builders.graphTooltipButton('Close')).toBeVisible();
    });
  };

  verifyRowMetricsPresent = async (
    rowName: string,
    expectedMetrics: GrafanaPanel[],
    serviceList?: GetService[],
  ) => {
    expectedMetrics = serviceList ? replaceWildcards(expectedMetrics, serviceList) : expectedMetrics;

    const expectedMetricsNames = expectedMetrics.map((e) => e.name);

    await this.elements.panelName.first().waitFor({ state: 'visible' });

    const availableMetrics = await this.collectTextsAcrossScroll(this.elements.panelName);

    expect
      .soft(
        availableMetrics,
        `Expected available metrics: \n${availableMetrics}\n for row ${rowName} to equal expected metrics: \n${expectedMetrics.map((metric) => metric.name).join(', ')}`,
      )
      .toEqual(expect.arrayContaining(expectedMetricsNames));
  };

  verifyRowPanelsHaveData = async (
    rowName: string,
    noDataMetrics: string[],
    timeout: Timeouts = Timeouts.ONE_MINUTE,
  ) => {
    let missingMetrics: string[] = [];
    const expectedNoDataMetrics = noDataMetrics.map((metric) => metric.trim());

    for (let i = 0; i <= timeout; i += Timeouts.THIRTY_SECONDS) {
      const noDataPanels = await this.collectTextsAcrossScroll(this.elements.noDataPanelName);

      missingMetrics = noDataPanels.filter((metric) => !expectedNoDataMetrics.includes(metric));

      if (missingMetrics.length == 0) break;

      //eslint-disable-next-line playwright/no-wait-for-timeout -- TODO: improve with better wait
      await this.page.waitForTimeout(Timeouts.THIRTY_SECONDS);
    }

    expect
      .soft(missingMetrics, `Metrics for row "${rowName}" without data are: ${missingMetrics}`)
      .toHaveLength(0);
  };

  // Rows mount one by one after the dashboard loads.
  verifyRowTitles = async (titlePattern: RegExp, expectedTitles: string[]) => {
    await expect
      .poll(
        async () =>
          (await this.elements.rowTitles.filter({ hasText: titlePattern }).allTextContents()).sort(),
        { timeout: Timeouts.THIRTY_SECONDS },
      )
      .toEqual([...expectedTitles].sort());
  };

  verifySlowQueriesPanel = async (timeFrame: string) => {
    await this.waitForDashboardToLoad();
    await this.elements.refreshButton.click();
    await expect(this.builders.panelContentByExactName('Slow queries')).toContainText(
      `the last ${timeFrame}`,
    );
    await expect(this.elements.slowQueriesCount).toHaveText(/^[1-9]\d*$/);
  };

  // toPass, not poll: a refresh that is still loading throws, and that has to be retried too.
  // The first fixedRows rows are compared in the panel's order, the rest sorted by sortColumn.
  verifyTableRowsAfterRefresh = async (
    panelName: string,
    sortColumn: string,
    expected: Record<string, string>[],
    timeout: Timeouts,
    fixedRows = 0,
  ) => {
    await expect(async () => {
      const rows = await this.getTableRowsAfterRefresh(panelName);
      const sorted = rows.slice(fixedRows).sort((a, b) => a[sortColumn].localeCompare(b[sortColumn]));

      expect([...rows.slice(0, fixedRows), ...sorted]).toEqual(expected);
    }).toPass({ intervals: [Timeouts.TEN_SECONDS], timeout });
  };

  waitForDashboardToLoad = async () => {
    const expectPanel = expect.configure({ timeout: Timeouts.ONE_MINUTE });

    await test.step('Wait for initial loading to finish', async () => {
      await expectPanel(this.elements.refreshButton).toBeVisible();
      await expectPanel(this.elements.loadingIndicator).toHaveCount(0);
      await expectPanel(this.elements.loadingText).toHaveCount(0);
    });
  };

  waitForPanelsInView = async () => {
    await this.waitForDashboardToLoad();
    await expect(this.elements.panelName).not.toHaveCount(0, { timeout: Timeouts.ONE_MINUTE });
    await expect(this.elements.loadingBar).toHaveCount(0, { timeout: Timeouts.ONE_MINUTE });
  };

  private changeRow = async (locator: Locator, error: string) => {
    let iterator = 0;

    // Grafana renders a row below the fold only once it is scrolled into view.
    for (let i = 0; (await locator.count()) == 0 && i < (await this.elements.gridItems.count()); i++) {
      await this.elements.gridItems.nth(i).scrollIntoViewIfNeeded();
    }

    await expect(locator, `${error}: row is not on the dashboard`).not.toHaveCount(0, {
      timeout: Timeouts.FIVE_SECONDS,
    });

    while ((await locator.count()) > 0) {
      if (iterator++ == 5) throw new Error(error);

      await locator.click();
      await locator.waitFor({ state: 'detached' });
    }
  };
}
