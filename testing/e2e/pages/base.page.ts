import { expect, Page, Locator } from '@playwright/test';
import { Timeouts } from '@helpers/timeouts';
import SnackbarComponent from '@components/snackbar.component';
import apiEndpoints from '@helpers/apiEndpoints';
import { escapeRegExp } from '@helpers/regex.helper';

export type DropdownName =
  | 'Service Name'
  | 'Node Name'
  | 'Environment'
  | 'ProxySQL Instance'
  | 'Node Namegroup'
  | 'Cluster'
  | 'Node'
  | 'Replication Set'
  | 'Replica Set'
  | 'MongoDB Node'
  | 'Shard / Replica Set'
  | 'Namespace'
  | 'Source Cluster'
  | 'Target Cluster'
  | 'ClusterSync Cluster'
  | 'ClusterSync Instance'
  | 'Search Service';

export interface NestedLocators {
  [key: string]: NestedLocator | boolean | undefined;
  locator?: Locator;
  verifyTimeRange?: boolean;
}

export type NestedLocator = Locator | NestedLocators;
export type NestedLocatorMap = Record<string, NestedLocator>;

export default abstract class BasePage {
  snackBar: SnackbarComponent;
  abstract builders: Record<string, (...args: never[]) => Locator>;
  abstract buttons: NestedLocatorMap;
  abstract elements: Record<string, Locator>;
  abstract inputs: Record<string, Locator>;
  abstract messages: Record<string, Locator>;

  constructor(protected page: Page) {
    this.snackBar = new SnackbarComponent(this.page);
  }

  protected alertWithText = (text: string | RegExp) =>
    this.page.getByRole('alert', { includeHidden: true }).filter({ hasText: text });

  duplicateCurrentPage = async (): Promise<Page> => {
    const url = this.page.url();
    const newPage = await this.page.context().newPage();

    await newPage.goto(url);
    await newPage.locator('#grafana-iframe').waitFor({ state: 'visible' });
    this.page = newPage;

    return newPage;
  };

  getVariableValues = async (dropDownName: DropdownName): Promise<string[]> => {
    const frame = this.grafanaIframe();
    const wrapper = frame.getByTestId('data-testid template variable').filter({ hasText: dropDownName });
    const combobox = wrapper.getByRole('combobox');

    // The wrapper's centre lands on its label when the selected value is short, which does not open the menu.
    await combobox.click({ timeout: Timeouts.THIRTY_SECONDS });

    const options = frame.getByRole('option');

    await options.first().waitFor({ state: 'visible', timeout: Timeouts.THIRTY_SECONDS });

    const values = (await options.allTextContents())
      .map((text) => text.trim())
      .filter((text) => text.length > 0);

    await this.page.keyboard.press('Escape');
    await expect(combobox).toHaveAttribute('aria-expanded', 'false', { timeout: Timeouts.THIRTY_SECONDS });

    return values;
  };

  protected grafanaIframe = () => this.page.frameLocator('//*[@id="grafana-iframe"]');

  protected menuOption = (name: string) => this.page.getByRole('option', { exact: true, name });

  // A click fired while the options menu is still closing is swallowed by its backdrop.
  selectMenuOption = async (select: Locator, option: string) => {
    await select.click();
    await this.menuOption(option).click();
    await expect(this.page.getByRole('listbox')).toBeHidden();
    await expect(select).toHaveText(option);
  };

  selectTimeRange = async (timeRange: string): Promise<void> => {
    await this.elements.timePickerOpenButton.click({ timeout: Timeouts.THIRTY_SECONDS });

    const timeRangeDialog = this.grafanaIframe().getByRole('dialog');
    const timeRangeLabel = timeRangeDialog
      .locator('label')
      .filter({
        hasText: timeRange,
      })
      .first();

    await timeRangeLabel.waitFor({ state: 'visible', timeout: Timeouts.THIRTY_SECONDS });
    await timeRangeLabel.click();
  };

  selectVariableValue = async (dropDownName: DropdownName, dropDownValue?: string): Promise<string> => {
    const frame = this.grafanaIframe();
    const wrapper = frame.getByTestId('data-testid template variable').filter({ hasText: dropDownName });
    const combobox = wrapper.getByRole('combobox');

    await wrapper.click({ timeout: Timeouts.THIRTY_SECONDS });

    // The options list is virtualized, so a value past the first rendered rows is absent from the DOM until filtered.
    if (dropDownValue) await combobox.pressSequentially(dropDownValue);

    const options = frame.getByRole('option');

    await options.first().waitFor({
      state: 'visible',
      timeout: Timeouts.THIRTY_SECONDS,
    });

    const valueToSelect = dropDownValue
      ? options.filter({
          hasText: new RegExp(`^${escapeRegExp(dropDownValue)}$`, 'i'),
        })
      : options.filter({
          hasText: /^(?!All$).+/i,
        });
    const selectedOption = (await valueToSelect.first().textContent())?.trim() ?? '';

    await valueToSelect.first().click({ timeout: Timeouts.THIRTY_SECONDS });
    await this.page.keyboard.press('Escape');

    await expect(combobox).toHaveAttribute('aria-expanded', 'false', { timeout: Timeouts.THIRTY_SECONDS });

    return selectedOption;
  };

  startRun = async (control: Locator): Promise<{ names: string[]; runId: string }> => {
    const started = this.page.waitForResponse((response) =>
      response.url().includes(apiEndpoints.advisors.start),
    );

    await control.click();

    const response = await started;

    expect(response.status(), await response.text()).toEqual(200);

    return {
      names: (response.request().postDataJSON() as { names: string[] }).names,
      runId: ((await response.json()) as { run_id: string }).run_id,
    };
  };

  switchPage = (page: Page) => {
    this.page = page;
  };
}
