import React from 'react';
import {
  render, screen, fireEvent, act, waitFor,
} from '@testing-library/react';
import { PanelProps } from '@grafana/data';
import { AssistantPanel, NO_MODEL_TEXT } from './AssistantPanel';
import { AssistantResponse } from './assistant.types';
import { askAssistant, getDashboardVersion, getSummary } from './assistant.service';

jest.mock('./assistant.service');

const getSummaryMock = getSummary as jest.MockedFunction<typeof getSummary>;
const askAssistantMock = askAssistant as jest.MockedFunction<typeof askAssistant>;
const getVersionMock = getDashboardVersion as jest.MockedFunction<typeof getDashboardVersion>;

const UID_VARIABLE = ['$', '{__dashboard.uid}'].join('');

const makeProps = (uid = 'pmm-home-u1') => ({
  replaceVariables: (s: string) => (s === UID_VARIABLE ? uid : s),
} as unknown as PanelProps);

const advance = async (ms: number) => {
  await act(async () => {
    jest.advanceTimersByTime(ms);
  });
};

const ask = async (text: string) => {
  fireEvent.change(screen.getByRole('textbox'), { target: { value: text } });
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Create panel' }));
  });
};

describe('AssistantPanel', () => {
  const reload = jest.fn();
  const originalLocation = window.location;

  beforeAll(() => {
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: { ...originalLocation, reload },
    });
  });

  afterAll(() => {
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  beforeEach(() => {
    jest.clearAllMocks();
    jest.useFakeTimers();
    getSummaryMock.mockResolvedValue({ summary: 'All good' });
    getVersionMock.mockResolvedValue(3);
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it('shows the summary', async () => {
    render(<AssistantPanel {...makeProps()} />);

    expect(await screen.findByText('All good')).toBeTruthy();
  });

  it('shows the no-model text and no button when there is no model', async () => {
    getSummaryMock.mockResolvedValue(null);
    render(<AssistantPanel {...makeProps()} />);

    expect(await screen.findByText(NO_MODEL_TEXT)).toBeTruthy();
    expect(screen.queryByText('Create panel')).toBeNull();
  });

  it('asks the assistant and shows the message and steps', async () => {
    askAssistantMock.mockResolvedValue({
      message: 'Here you go',
      steps: [
        { tool: 'pmm_list_metrics', ok: true, summary: 'found 3' },
        { tool: 'pmm_add_panel', ok: false, summary: '<b>boom</b>' },
      ],
    });
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByText('All good');

    const button = screen.getByRole('button', { name: 'Create panel' }) as HTMLButtonElement;

    expect(button.disabled).toBe(true);
    await ask('show active connections');

    expect(await screen.findByText('Here you go')).toBeTruthy();
    expect(askAssistantMock).toHaveBeenCalledTimes(1);
    expect(askAssistantMock).toHaveBeenCalledWith('show active connections');
    expect(screen.getByText('pmm_list_metrics')).toBeTruthy();
    expect(screen.getByText('pmm_add_panel')).toBeTruthy();
    expect(screen.getByLabelText('succeeded')).toBeTruthy();
    expect(screen.getByLabelText('failed')).toBeTruthy();
    expect(screen.getByText('<b>boom</b>')).toBeTruthy();
    expect(reload).not.toHaveBeenCalled();
  });

  it('reloads after 1.5 s when a panel was created', async () => {
    askAssistantMock.mockResolvedValue({
      message: 'Done',
      panel: { panel_id: 4, dashboard_url: '/graph/d/x' },
    });
    render(<AssistantPanel {...makeProps('')} />);
    await screen.findByText('All good');
    await ask('x');
    await screen.findByText('Done');

    await advance(1400);
    expect(reload).not.toHaveBeenCalled();
    await advance(100);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('does not reload when the response arrives after unmount', async () => {
    let resolveAsk: (r: AssistantResponse) => void = () => {};

    askAssistantMock.mockReturnValue(new Promise((resolve) => {
      resolveAsk = resolve;
    }));

    const { unmount } = render(<AssistantPanel {...makeProps('')} />);

    await screen.findByText('All good');
    await ask('x');

    unmount();

    await act(async () => {
      resolveAsk({ message: 'Done', panel: { panel_id: 4, dashboard_url: '/graph/d/x' } });
    });
    await advance(2000);
    expect(reload).not.toHaveBeenCalled();
  });

  it('shows the server error text', async () => {
    askAssistantMock.mockRejectedValue({ isAxiosError: true, response: { data: { error: 'prompt too long' } } });
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByText('All good');
    await ask('x');

    expect(await screen.findByText('prompt too long')).toBeTruthy();
  });

  it('shows a generic error when the server gives none', async () => {
    askAssistantMock.mockRejectedValue(new Error('network'));
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByText('All good');
    await ask('x');

    expect(await screen.findByText('Something went wrong. Try again.')).toBeTruthy();
  });

  it('reloads once when the dashboard version changes', async () => {
    getVersionMock.mockResolvedValueOnce(3).mockResolvedValue(4);
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByText('All good');

    await advance(10000);
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
    await advance(10000);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('does not watch without a dashboard uid', async () => {
    render(<AssistantPanel {...makeProps(UID_VARIABLE)} />);
    await screen.findByText('All good');

    await advance(10000);
    expect(getVersionMock).not.toHaveBeenCalled();
  });

  it('does not reload on a version change while a request is running', async () => {
    getVersionMock.mockResolvedValueOnce(3).mockResolvedValue(4);
    askAssistantMock.mockReturnValue(new Promise(() => {}));
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByText('All good');
    await ask('x');

    await advance(10000);
    expect(await screen.findByText('Working…')).toBeTruthy();
    expect(getVersionMock).toHaveBeenCalledTimes(3);
    expect(reload).not.toHaveBeenCalled();
  });
});
