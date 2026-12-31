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
  ticketUrlTemplate: '',
  dailyTokenLimit: 0,
  enforceDailyTokenLimit: false,
};
const ON: AssistantSettings = {
  enabled: true,
  baseUrl: 'https://api.example.com/v1',
  model: 'm1',
  reasoningEffort: 'low',
  apiKeySet: true,
  ticketUrlTemplate: 'https://jira.example.com/create?summary={title}',
  dailyTokenLimit: 0,
  enforceDailyTokenLimit: false,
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

    fireEvent.click(
      screen.getByRole('switch', {
        name: 'Turn on PMM Assistant for all users',
      })
    );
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
      ticketUrlTemplate: '',
      dailyTokenLimit: 0,
      enforceDailyTokenLimit: false,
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
      ticketUrlTemplate: 'https://jira.example.com/create?summary={title}',
      dailyTokenLimit: 0,
      enforceDailyTokenLimit: false,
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

  it.each([
    'https://jira.example.com/create?description={text}',
    'https://{title}.example.com/',
    'jira.example.com/{title}',
  ])('refuses %s as the ticket address', async (address) => {
    await renderSection(ON);

    type('Ticket address', address);

    expect(
      await screen.findByText(
        /^Enter an http or https URL with \{title\} in it/
      )
    ).toBeInTheDocument();
    expect(screen.getByTestId('assistant-save')).toBeDisabled();
  });

  it('refuses a ticket address that is too long', async () => {
    await renderSection(ON);

    type(
      'Ticket address',
      `https://jira.example.com/{title}${'a'.repeat(2048)}`
    );

    expect(
      await screen.findByText('Use at most 2,048 characters.')
    ).toBeInTheDocument();
  });

  it('removes the ticket address', async () => {
    await renderSection(ON);

    type('Ticket address', ' ');
    await waitFor(() =>
      expect(screen.getByTestId('assistant-save')).toBeEnabled()
    );
    fireEvent.click(screen.getByTestId('assistant-save'));

    await waitFor(() => expect(changeMock).toHaveBeenCalledOnce());
    expect(changeMock.mock.calls[0][0]).toMatchObject({
      ticketUrlTemplate: '',
    });
  });

  const refuse = () =>
    screen.getByRole('switch', { name: /^Refuse questions over the limit/ });

  it('limits the tokens of each user', async () => {
    await renderSection(ON);
    expect(screen.getByLabelText('Tokens per user and day')).toHaveValue('');
    expect(refuse()).toBeDisabled();

    type('Tokens per user and day', ' 500000 ');
    await waitFor(() => expect(refuse()).toBeEnabled());
    fireEvent.click(refuse());
    await waitFor(() =>
      expect(screen.getByTestId('assistant-save')).toBeEnabled()
    );
    fireEvent.click(screen.getByTestId('assistant-save'));

    await waitFor(() => expect(changeMock).toHaveBeenCalledOnce());
    expect(changeMock.mock.calls[0][0]).toMatchObject({
      dailyTokenLimit: 500000,
      enforceDailyTokenLimit: true,
    });
  });

  it('turns the token limit off with an empty field', async () => {
    await renderSection({ ...ON, dailyTokenLimit: 500000 });
    expect(screen.getByLabelText('Tokens per user and day')).toHaveValue(
      '500000'
    );

    type('Tokens per user and day', '');
    await waitFor(() =>
      expect(screen.getByTestId('assistant-save')).toBeEnabled()
    );
    fireEvent.click(screen.getByTestId('assistant-save'));

    await waitFor(() => expect(changeMock).toHaveBeenCalledOnce());
    expect(changeMock.mock.calls[0][0]).toMatchObject({ dailyTokenLimit: 0 });
  });

  it.each(['-1', '1.5', '500,000', '1e6', '99999999999999999999'])(
    'refuses %s as the token limit',
    async (limit) => {
      await renderSection(ON);

      type('Tokens per user and day', limit);

      expect(
        await screen.findByText(/^Enter a whole number without separators/)
      ).toBeInTheDocument();
      expect(screen.getByTestId('assistant-save')).toBeDisabled();
    }
  );

  it('links to the usage', async () => {
    await renderSection(ON);

    expect(
      screen.getByRole('link', {
        name: 'See the tokens and cost by day, user and model',
      })
    ).toHaveAttribute('href', '/assistant/usage');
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
