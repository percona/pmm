import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import * as assistantApi from 'api/assistant';
import type { AssistantSettings } from 'types/assistant.types';
import { TestWrapper } from 'utils/testWrapper';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { AssistantSection } from './AssistantSection';

vi.mock('api/assistant');
vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));

const getMock = vi.mocked(assistantApi.getAssistantSettings);
const changeMock = vi.mocked(assistantApi.changeAssistantSettings);
const testMock = vi.mocked(assistantApi.testAssistantConnection);

const OFF: AssistantSettings = {
  enabled: false,
  baseUrl: '',
  model: '',
  reasoningEffort: '',
  apiKeySet: false,
};
const ON: AssistantSettings = {
  enabled: true,
  baseUrl: 'https://api.example.com/v1',
  model: 'm1',
  reasoningEffort: 'low',
  apiKeySet: true,
};

const renderSection = async (settings: AssistantSettings) => {
  getMock.mockResolvedValue(settings);
  render(
    <TestWrapper>
      {wrapWithQueryProvider(<AssistantSection mcpEnabled />)}
    </TestWrapper>
  );
  await screen.findByTestId('assistant-settings-form');
};

const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

describe('AssistantSection', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    changeMock.mockResolvedValue(ON);
  });

  it('tells what goes to the provider, and who can cause costs', async () => {
    await renderSection(OFF);

    expect(
      screen.getByText(/the PMM data needed to answer them, are sent/)
    ).toHaveTextContent(
      /query texts and plans, .*metrics, alerts, .*client hosts, .*shared investigations\.$/
    );
    expect(
      screen.getByText(/^Any signed-in user .*set a spending limit/)
    ).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Read the PMM Assistant documentation' })
    ).toHaveAttribute(
      'href',
      expect.stringMatching(/use\/pmm-assistant\.html$/)
    );
  });

  it('saves the provider and does not keep the key in the form', async () => {
    await renderSection(OFF);

    fireEvent.click(screen.getByRole('switch'));
    type('Base URL', ' https://api.example.com/v1 ');
    type('Model', 'm1');
    type('API key', 'fake-key');
    await waitFor(() =>
      expect(screen.getByTestId('assistant-save')).toBeEnabled()
    );
    fireEvent.click(screen.getByTestId('assistant-save'));

    await waitFor(() => expect(changeMock).toHaveBeenCalledOnce());
    expect(changeMock.mock.calls[0][0]).toEqual({
      enabled: true,
      baseUrl: 'https://api.example.com/v1',
      model: 'm1',
      reasoningEffort: '',
      apiKey: 'fake-key',
    });
    await waitFor(() =>
      expect(screen.getByLabelText('API key')).toHaveValue('')
    );
    expect(screen.getByText(/A key is stored/)).toBeInTheDocument();
  });

  it('leaves the stored key out of other changes', async () => {
    await renderSection(ON);

    type('Model', 'm2');
    await waitFor(() =>
      expect(screen.getByTestId('assistant-save')).toBeEnabled()
    );
    fireEvent.click(screen.getByTestId('assistant-save'));

    await waitFor(() => expect(changeMock).toHaveBeenCalledOnce());
    expect(changeMock.mock.calls[0][0]).toEqual({
      enabled: true,
      baseUrl: 'https://api.example.com/v1',
      model: 'm2',
      reasoningEffort: 'low',
    });
  });

  it('needs a base URL and a model to be on', async () => {
    await renderSection(ON);

    type('Model', '');
    type('Base URL', 'api.example.com');

    expect(
      await screen.findByText('Required to turn on the assistant.')
    ).toBeInTheDocument();
    expect(screen.getByText('Enter an http or https URL.')).toBeInTheDocument();
    expect(screen.getByTestId('assistant-save')).toBeDisabled();
  });

  it('says when another address drops the stored key', async () => {
    await renderSection(ON);

    type('Base URL', 'https://api.example.com/v2');
    expect(screen.getByText(/A key is stored/)).toBeInTheDocument();
    type('Base URL', 'https://other.example.com/v1');

    expect(
      screen.getByText(/The stored key belongs to the previous address/)
    ).toBeInTheDocument();
  });

  it('removes the stored key', async () => {
    changeMock.mockResolvedValue({ ...ON, apiKeySet: false });
    await renderSection(ON);

    fireEvent.click(screen.getByTestId('assistant-remove-key'));

    await waitFor(() =>
      expect(
        screen.queryByTestId('assistant-remove-key')
      ).not.toBeInTheDocument()
    );
    expect(changeMock.mock.calls[0][0]).toEqual({ apiKey: '' });
  });

  it('tests only saved settings and shows why a test failed', async () => {
    testMock.mockResolvedValue({
      ok: false,
      reason: 'The model provider refused the key.',
    });
    await renderSection(ON);

    fireEvent.click(screen.getByTestId('assistant-test'));
    expect(
      await screen.findByTestId('assistant-test-result')
    ).toHaveTextContent('The model provider refused the key.');

    type('Model', 'm2');
    await waitFor(() =>
      expect(screen.getByTestId('assistant-test')).toBeDisabled()
    );
  });
});
