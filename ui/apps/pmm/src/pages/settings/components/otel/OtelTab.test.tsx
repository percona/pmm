import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AxiosError, AxiosHeaders } from 'axios';
import * as otelApi from 'api/otel';
import { SETTINGS_MOCK } from 'api/__mocks__/settings';
import { OtelSettings, Settings } from 'types/settings.types';
import { TestWrapper } from 'utils/testWrapper';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import { OtelTab } from './OtelTab';

vi.mock('api/otel');
vi.mock('api/settings');

const updateMock = vi.mocked(otelApi.updateOtelSettings);
const testMock = vi.mocked(otelApi.testMasking);

const settingsWith = (otel: Partial<OtelSettings>): Settings => ({
  ...SETTINGS_MOCK,
  otel: { ...SETTINGS_MOCK.otel!, ...otel },
});

const tab = (settings: Settings) => (
  <TestWrapper>
    {wrapWithSnackbarProvider(
      wrapWithQueryProvider(<OtelTab settings={settings} />)
    )}
  </TestWrapper>
);

const renderTab = (otel: Partial<OtelSettings> = {}) =>
  render(tab(settingsWith(otel)));

const refusal = (message: string, status = 400) => {
  const config = { headers: new AxiosHeaders() };
  return new AxiosError('failed', undefined, config, undefined, {
    data: { message },
    status,
    statusText: '',
    headers: {},
    config,
  });
};

const names = () => screen.getByTestId('mask-names-input');
const patterns = () => screen.getByTestId('mask-patterns-input');
const sample = () => screen.getByTestId('masking-test-input');
const applyButton = () => screen.getByTestId('masking-rules-button');
const testButton = () => screen.getByTestId('masking-test-button');
const result = () => screen.queryByTestId('masking-test-result');

const type = (field: HTMLElement, value: string) =>
  fireEvent.change(field, { target: { value } });

const click = async (button: HTMLElement) => {
  await waitFor(() => expect(button).toBeEnabled());
  fireEvent.click(button);
};

describe('OtelTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    updateMock.mockResolvedValue(SETTINGS_MOCK);
    testMock.mockResolvedValue({ text: 'checked in [REDACTED]' });
  });

  it('shows the stored rules, one per line', () => {
    renderTab();

    expect(names()).toHaveValue('badge_no\ncustomer_pin');
    expect(patterns()).toHaveValue('EMP-[0-9]{6}');
    expect(applyButton()).toBeDisabled();
  });

  it('says when log storage is off', () => {
    const { unmount } = renderTab();
    expect(screen.queryByTestId('otel-storage-off')).not.toBeInTheDocument();
    unmount();

    renderTab({ collectorEnabled: false });
    expect(screen.getByTestId('otel-storage-off')).toBeInTheDocument();
  });

  it('says that a pattern has to cover the whole secret', () => {
    renderTab();

    expect(patterns()).toHaveAccessibleDescription(
      'One regular expression (Go syntax) per line. PMM masks only the match, so a pattern has to cover the whole secret. Never enter a secret itself.'
    );
  });

  it('keeps browser spelling services away from the texts', () => {
    renderTab();

    [names(), patterns(), sample()].forEach((field) =>
      expect(field).toHaveAttribute('spellcheck', 'false')
    );
  });

  describe('saving', () => {
    it('sends only the changed list', async () => {
      updateMock.mockResolvedValue(
        settingsWith({ maskPatterns: ['EMP-[0-9]{6}', 'CARD [0-9]+ '] })
      );
      renderTab();

      type(patterns(), 'EMP-[0-9]{6}\n\nCARD [0-9]+ ');
      await click(applyButton());

      expect(await screen.findByText('Settings updated')).toBeInTheDocument();
      expect(updateMock.mock.calls[0][0]).toEqual({
        maskPatterns: { values: ['EMP-[0-9]{6}', 'CARD [0-9]+ '] },
      });
      await waitFor(() =>
        expect(patterns()).toHaveValue('EMP-[0-9]{6}\nCARD [0-9]+ ')
      );
      expect(applyButton()).toBeDisabled();
    });

    it('sends no list whose rules are the same', async () => {
      const { rerender } = renderTab();

      type(names(), 'badge_no\ncustomer_pin\n');
      type(patterns(), 'CARD');
      await click(applyButton());

      await waitFor(() => expect(updateMock).toHaveBeenCalledTimes(1));
      expect(updateMock.mock.calls[0][0]).toEqual({
        maskPatterns: { values: ['CARD'] },
      });

      // Somebody else changes the names while the page has an empty line more.
      await waitFor(() => expect(applyButton()).toBeDisabled());
      type(names(), 'badge_no\ncustomer_pin\n');
      rerender(tab(settingsWith({ maskNames: ['pin'] })));
      await waitFor(() => expect(names()).toHaveValue('pin'));
    });

    it('saves nothing when only an empty line is new', async () => {
      renderTab();

      type(names(), 'badge_no\ncustomer_pin\n');
      await click(applyButton());

      await waitFor(() =>
        expect(names()).toHaveValue('badge_no\ncustomer_pin')
      );
      expect(applyButton()).toBeDisabled();
      expect(updateMock).not.toHaveBeenCalled();
    });

    it('sends an empty list for a cleared field', async () => {
      renderTab();

      type(names(), '');
      await click(applyButton());

      await waitFor(() => expect(updateMock).toHaveBeenCalled());
      expect(updateMock.mock.calls[0][0]).toEqual({
        maskNames: { values: [] },
      });
    });

    it('shows a rule that somebody else added to the other list', async () => {
      updateMock.mockResolvedValue(
        settingsWith({ maskNames: ['pin', 'api_name'], maskPatterns: ['CARD'] })
      );
      renderTab();

      type(patterns(), 'CARD');
      await click(applyButton());

      await waitFor(() => expect(names()).toHaveValue('pin\napi_name'));
    });

    it('shows a refused rule at its field and keeps the text', async () => {
      updateMock.mockRejectedValue(
        refusal(
          "Invalid argument: otel mask rules: pattern 'EMP-(': missing closing )."
        )
      );
      renderTab();

      type(patterns(), 'EMP-(');
      await click(applyButton());

      expect(
        await screen.findByText("pattern 'EMP-(': missing closing )")
      ).toBeInTheDocument();
      expect(patterns()).toBeInvalid();
      expect(names()).toBeValid();
      expect(patterns()).toHaveValue('EMP-(');
      expect(screen.queryByText('Settings updated')).not.toBeInTheDocument();

      // The reason stays until the refused list changes.
      type(names(), 'pin');
      await waitFor(() => expect(names()).toHaveValue('pin'));
      expect(patterns()).toBeInvalid();
      expect(applyButton()).toBeDisabled();

      type(patterns(), 'EMP-[0-9]+');
      await waitFor(() => expect(patterns()).toBeValid());
      expect(applyButton()).toBeEnabled();
    });

    it('takes back a refusal for both lists when one of them changes', async () => {
      updateMock.mockRejectedValue(
        refusal(
          'Invalid argument: otel mask rules: should be at most 50 names and patterns together.'
        )
      );
      renderTab();

      type(patterns(), 'CARD');
      await click(applyButton());
      await waitFor(() => expect(patterns()).toBeInvalid());

      type(names(), 'pin');
      await waitFor(() => expect(patterns()).toBeValid());
      expect(applyButton()).toBeEnabled();
    });

    it('shows another error of the server and keeps the text', async () => {
      updateMock.mockRejectedValue(refusal('Internal server error.', 500));
      renderTab();

      type(names(), 'pin');
      await click(applyButton());

      expect(
        await screen.findByText('Internal server error.')
      ).toBeInTheDocument();
      expect(names()).toHaveValue('pin');
      expect(names()).toBeValid();
    });

    it('refuses an unusable name before sending', async () => {
      renderTab();

      type(names(), 'badge no');

      await waitFor(() => expect(names()).toBeInvalid());
      expect(applyButton()).toBeDisabled();
      expect(testButton()).toBeDisabled();
    });

    it('clears the error for too many rules in both fields', async () => {
      renderTab({
        maskNames: Array.from({ length: 49 }, (_, i) => `name_${i}`),
        maskPatterns: ['A'],
      });

      type(patterns(), 'A\nB');
      await waitFor(() => expect(names()).toBeInvalid());
      expect(patterns()).toBeInvalid();

      type(names(), 'name_0');
      await waitFor(() => expect(patterns()).toBeValid());
      expect(names()).toBeValid();
    });

    it('keeps typed text when the settings are read again', async () => {
      const { rerender } = renderTab();

      type(patterns(), 'CARD');
      rerender(tab(settingsWith({ maskNames: ['pin'], maskPatterns: ['X'] })));

      await waitFor(() => expect(names()).toHaveValue('pin'));
      expect(patterns()).toHaveValue('CARD');
    });
  });

  describe('testing', () => {
    it('tests the rules on the screen and saves nothing', async () => {
      renderTab();
      expect(testButton()).toBeDisabled();

      type(patterns(), 'CARD');
      type(sample(), 'checked in CARD');
      await click(testButton());

      await waitFor(() =>
        expect(result()).toHaveTextContent('checked in [REDACTED]')
      );
      expect(testMock.mock.calls[0][0]).toEqual({
        text: 'checked in CARD',
        maskNames: { values: ['badge_no', 'customer_pin'] },
        maskPatterns: { values: ['CARD'] },
      });
      expect(updateMock).not.toHaveBeenCalled();
    });

    it('says when nothing was masked', async () => {
      testMock.mockImplementation(async ({ text }) => ({ text }));
      renderTab();

      type(sample(), 'an ordinary line');
      await click(testButton());

      await waitFor(() =>
        expect(result()).toHaveTextContent('Nothing was masked')
      );
    });

    it.each([
      ['the sample', () => type(sample(), 'another line')],
      ['a rule', () => type(names(), 'pin')],
    ])('hides the result when %s changes', async (_, change) => {
      renderTab();
      type(sample(), 'checked in EMP-123456');
      await click(testButton());
      await waitFor(() => expect(result()).toBeInTheDocument());

      change();

      await waitFor(() => expect(result()).not.toBeInTheDocument());
    });

    it('shows a refused rule at its field', async () => {
      testMock.mockRejectedValue(
        refusal(
          "Invalid argument: otel mask rules: pattern 'x*': should not match an empty text."
        )
      );
      renderTab();

      type(patterns(), 'x*');
      type(sample(), 'text');
      await click(testButton());

      expect(
        await screen.findByText("pattern 'x*': should not match an empty text")
      ).toBeInTheDocument();
      expect(patterns()).toBeInvalid();
      expect(result()).not.toBeInTheDocument();
    });

    it('keeps the refusal of the save when a test is refused later', async () => {
      let refuse = (_: Error) => {};
      testMock.mockReturnValue(
        new Promise((_, reject) => {
          refuse = reject;
        })
      );
      updateMock.mockRejectedValue(
        refusal(
          "Invalid argument: otel mask rules: pattern 'EMP-(': missing closing )."
        )
      );
      renderTab();

      type(patterns(), 'x*');
      type(sample(), 'text');
      await click(testButton());
      await waitFor(() => expect(testMock).toHaveBeenCalled());
      type(patterns(), 'EMP-(');
      await click(applyButton());
      await screen.findByText("pattern 'EMP-(': missing closing )");

      refuse(
        refusal(
          "Invalid argument: otel mask rules: pattern 'x*': should not match an empty text."
        )
      );

      await waitFor(() => expect(testButton()).toHaveTextContent('Test rules'));
      expect(
        screen.getByText("pattern 'EMP-(': missing closing )")
      ).toBeInTheDocument();
      expect(patterns()).toBeInvalid();
      expect(applyButton()).toBeDisabled();
    });

    it('ignores a late refusal of a text that is corrected meanwhile', async () => {
      let refuse = (_: Error) => {};
      testMock.mockReturnValue(
        new Promise((_, reject) => {
          refuse = reject;
        })
      );
      renderTab();

      type(patterns(), 'EMP-(');
      type(sample(), 'text');
      await click(testButton());
      await waitFor(() => expect(testMock).toHaveBeenCalled());
      type(patterns(), 'EMP-[0-9]+');
      refuse(
        refusal(
          "Invalid argument: otel mask rules: pattern 'EMP-(': missing closing )."
        )
      );

      await waitFor(() => expect(testButton()).toBeEnabled());
      expect(patterns()).toBeValid();
      expect(
        screen.queryByText("pattern 'EMP-(': missing closing )")
      ).not.toBeInTheDocument();
      expect(applyButton()).toBeEnabled();
    });
  });
});
