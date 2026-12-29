import pmmTest from '@fixtures/pmmTest';
import { expect } from '@playwright/test';

const scansKept = { key: 'RUN_RETENTION', underMinimum: 9 };

pmmTest.beforeEach(async ({ grafanaHelper }) => {
  await grafanaHelper.authorizeSession();
});

pmmTest(
  'PMM-T00020 - Verify Settings shows every scan setting on its tab with its allowed range and nothing to save, and says scans log in to no database @operations',
  async ({ operationsSettingsPage, page }) => {
    await page.goto(operationsSettingsPage.url);
    await expect(operationsSettingsPage.elements.title).toBeVisible();

    const { fieldsByTab } = operationsSettingsPage;

    for (const tab of Object.keys(fieldsByTab) as (keyof typeof fieldsByTab)[]) {
      await pmmTest.step(`Verify the ${tab} tab`, async () => {
        await operationsSettingsPage.builders.tab(tab).click();

        for (const field of fieldsByTab[tab]) {
          await expect(operationsSettingsPage.builders.field(field)).toBeVisible();
        }

        for (const [field, range] of Object.entries(operationsSettingsPage.rangesByTab[tab])) {
          await expect(operationsSettingsPage.builders.field(field)).toHaveAccessibleDescription(range);
        }

        await expect(operationsSettingsPage.buttons.save).toBeDisabled();
      });
    }

    await pmmTest.step('Verify Connect to MongoDB says scans read MongoDB without credentials', async () => {
      await operationsSettingsPage.builders.tab('General').click();
      await expect(
        operationsSettingsPage.builders.help(operationsSettingsPage.credentialFreeScanHelp),
      ).toBeVisible();
    });
  },
);

pmmTest.describe('Change a setting', () => {
  let deployedValueFound = false;

  pmmTest.beforeEach(async ({ operationsApi }) => {
    deployedValueFound = !(await operationsApi.getSetting(scansKept.key)).has_override;
    expect(deployedValueFound, `nothing overrides ${scansKept.key} before the test`).toBe(true);
  });

  pmmTest.afterEach(async ({ operationsApi }) => {
    if (!deployedValueFound) return;

    expect(
      (await operationsApi.resetSetting(scansKept.key)).has_override,
      `${scansKept.key} is back to its deployed value`,
    ).toBe(false);
  });

  pmmTest(
    'PMM-T00021 - Verify the form refuses a setting outside its range without saving it, a saved one persists marked overridden with its default, and Reset puts the default back @operations',
    async ({ operationsApi, operationsSettingsPage, page }) => {
      const { default_value: defaultValue } = await operationsApi.getSetting(scansKept.key);
      const { label, unit } = operationsSettingsPage.scansKept;
      const field = operationsSettingsPage.builders.field(`${label} (${unit})`);
      const changed = String(Number(defaultValue) + 1);

      expect(Number(defaultValue), `the deployed ${label}`).toBeGreaterThan(0);

      await pmmTest.step(
        `Verify ${label} refuses zero and a value under its minimum before saving`,
        async () => {
          await page.goto(operationsSettingsPage.url);
          await operationsSettingsPage.builders.tab('Advanced').click();

          for (const value of ['0', String(scansKept.underMinimum)]) {
            await field.fill(value);
            await expect(field).toHaveAttribute('aria-invalid', 'true');
            await expect(operationsSettingsPage.buttons.save).toBeDisabled();
          }
        },
      );

      await pmmTest.step(`Change ${label} and save it`, async () => {
        await page.goto(operationsSettingsPage.url);
        await operationsSettingsPage.builders.tab('Advanced').click();
        await field.fill(changed);
        await operationsSettingsPage.buttons.save.click();
        await expect(operationsSettingsPage.messages.saved).toBeVisible();
      });

      await pmmTest.step('Verify the saved value persists, marked overridden with its default', async () => {
        await page.reload();
        await operationsSettingsPage.builders.tab('Advanced').click();
        await expect(field).toHaveValue(changed);
        await expect(operationsSettingsPage.elements.scansKeptOverridden).toBeVisible();
        await expect(
          operationsSettingsPage.builders.defaultValue(`${String(defaultValue)} ${unit}`),
        ).toBeVisible();
      });

      await pmmTest.step('Verify Reset puts the default back', async () => {
        await operationsSettingsPage.buttons.resetScansKept.click();
        await expect(operationsSettingsPage.builders.resetMessage(label)).toBeVisible();
        await expect(field).toHaveValue(String(defaultValue));
        await expect(operationsSettingsPage.elements.scansKeptOverridden).toBeHidden();
      });
    },
  );
});
