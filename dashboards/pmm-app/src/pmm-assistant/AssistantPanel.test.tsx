import React from 'react';
import {
  render, screen, fireEvent, act, waitFor,
} from '@testing-library/react';
import { PanelProps } from '@grafana/data';
import { AssistantPanel, NO_MODEL_TEXT } from './AssistantPanel';
import { AssistantResponse } from './assistant.types';
import * as store from './assistant.store';
import { askAssistant, getDashboardVersion, hasModel } from './assistant.service';

jest.mock('./assistant.service');
jest.mock('./assistant.store', () => {
  const actual = jest.requireActual('./assistant.store');

  return { ...actual, getPendingRequest: jest.fn(actual.getPendingRequest) };
});

const hasModelMock = hasModel as jest.MockedFunction<typeof hasModel>;
const askAssistantMock = askAssistant as jest.MockedFunction<typeof askAssistant>;
const getVersionMock = getDashboardVersion as jest.MockedFunction<typeof getDashboardVersion>;

const UID_VARIABLE = ['$', '{__dashboard.uid}'].join('');

let homeUid = 'pmm-home-u0';
let homeCount = 0;

const PANEL_HEIGHT = 300;

const makeProps = (uid = homeUid) => ({
  height: PANEL_HEIGHT,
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
    homeCount += 1;
    homeUid = `pmm-home-u${homeCount}`;
    window.sessionStorage.clear();
    hasModelMock.mockResolvedValue(true);
    getVersionMock.mockResolvedValue(3);
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it('scrolls its content within the panel height', async () => {
    render(<AssistantPanel {...makeProps()} />);

    const textBox = await screen.findByRole('textbox');

    expect(textBox.parentElement).toHaveStyle({ height: `${PANEL_HEIGHT}px`, overflowY: 'auto' });
  });

  it('does not shrink the text box to fit the panel', async () => {
    render(<AssistantPanel {...makeProps()} />);

    await screen.findByRole('textbox');

    expect(screen.getByPlaceholderText('Ask PMM for a panel')).toHaveStyle({ flexShrink: '0' });
  });

  it('shows a loading indicator until it knows whether a model is configured', async () => {
    let resolve: (has: boolean) => void = () => {};

    hasModelMock.mockReturnValue(new Promise((r) => {
      resolve = r;
    }));
    render(<AssistantPanel {...makeProps()} />);

    expect(screen.getByText('Loading…')).toBeTruthy();
    expect(screen.queryByRole('textbox')).toBeNull();

    await act(async () => resolve(true));

    expect(screen.queryByText('Loading…')).toBeNull();
    expect(screen.getByRole('textbox')).toBeTruthy();
  });

  it('shows the prompt box when the model check fails', async () => {
    hasModelMock.mockRejectedValue(new Error('network'));
    render(<AssistantPanel {...makeProps()} />);

    expect(await screen.findByRole('textbox')).toBeTruthy();
    expect(screen.queryByText('Loading…')).toBeNull();
  });

  it('shows the prompt box when a model is configured', async () => {
    render(<AssistantPanel {...makeProps()} />);

    expect(await screen.findByRole('button', { name: 'Create panel' })).toBeTruthy();
    expect(hasModelMock).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(NO_MODEL_TEXT)).toBeNull();
  });

  it('shows the no-model text and no button when there is no model', async () => {
    hasModelMock.mockResolvedValue(false);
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
    await screen.findByRole('textbox');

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
    await screen.findByRole('textbox');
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

    await screen.findByRole('textbox');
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
    await screen.findByRole('textbox');
    await ask('x');

    expect(await screen.findByText('prompt too long')).toBeTruthy();
  });

  it('shows the server text, not the no-model text, when the assistant answers 501', async () => {
    const text = 'Enable MCP in PMM Settings to create panels from a prompt.';

    askAssistantMock.mockRejectedValue({
      isAxiosError: true,
      response: { status: 501, data: { error: text } },
    });
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByRole('textbox');
    await ask('x');

    expect(await screen.findByText(text)).toBeTruthy();
    expect(screen.queryByText(NO_MODEL_TEXT)).toBeNull();
    expect(screen.getByRole('button', { name: 'Create panel' })).toBeTruthy();
  });

  it('shows a generic error when the server gives none', async () => {
    askAssistantMock.mockRejectedValue(new Error('network'));
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByRole('textbox');
    await ask('x');

    expect(await screen.findByText('Something went wrong. Try again.')).toBeTruthy();
  });

  it('reloads once when the dashboard version changes', async () => {
    getVersionMock.mockResolvedValueOnce(3).mockResolvedValue(4);
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByRole('textbox');

    await advance(10000);
    await waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
    await advance(10000);
    expect(reload).toHaveBeenCalledTimes(1);
  });

  it('does not watch without a dashboard uid', async () => {
    render(<AssistantPanel {...makeProps(UID_VARIABLE)} />);
    await screen.findByRole('textbox');

    await advance(10000);
    expect(getVersionMock).not.toHaveBeenCalled();
  });

  it('does not reload on a version change while a request is running', async () => {
    getVersionMock.mockResolvedValueOnce(3).mockResolvedValue(4);
    askAssistantMock.mockReturnValue(new Promise(() => {}));
    render(<AssistantPanel {...makeProps()} />);
    await screen.findByRole('textbox');
    await ask('x');

    await advance(10000);
    expect(await screen.findByText('Working…')).toBeTruthy();
    expect(getVersionMock).toHaveBeenCalledTimes(3);
    expect(reload).not.toHaveBeenCalled();
  });

  describe('when the Home is reloaded under the panel', () => {
    const response: AssistantResponse = {
      message: 'Here you go',
      steps: [{ tool: 'pmm_add_panel', ok: true, summary: 'added' }],
    };

    it('shows the pending request and its result in a new instance', async () => {
      let resolveAsk: (r: AssistantResponse) => void = () => {};

      askAssistantMock.mockReturnValue(new Promise((resolve) => {
        resolveAsk = resolve;
      }));

      const first = render(<AssistantPanel {...makeProps()} />);

      await screen.findByRole('textbox');
      await ask('x');
      first.unmount();

      render(<AssistantPanel {...makeProps()} />);

      expect(await screen.findByText('Working…')).toBeTruthy();
      expect((screen.getByRole('button', { name: 'Create panel' }) as HTMLButtonElement).disabled).toBe(true);

      await act(async () => {
        resolveAsk(response);
      });

      expect(await screen.findByText('Here you go')).toBeTruthy();
      expect(screen.getByText('pmm_add_panel')).toBeTruthy();
      expect(screen.queryByText('Working…')).toBeNull();
      expect(askAssistantMock).toHaveBeenCalledTimes(1);
    });

    it('shows the result when the request settles between render and effects', async () => {
      const uid = homeUid;
      const pendingMock = store.getPendingRequest as jest.MockedFunction<typeof store.getPendingRequest>;
      const realPending = jest.requireActual('./assistant.store').getPendingRequest;

      window.sessionStorage.setItem(`pmm-assistant-result:${uid}`, JSON.stringify(response));
      pendingMock.mockImplementationOnce(() => new Promise(() => {}));

      try {
        render(<AssistantPanel {...makeProps(uid)} />);

        expect(await screen.findByText('Here you go')).toBeTruthy();
        expect(screen.queryByText('Working…')).toBeNull();
      } finally {
        pendingMock.mockImplementation(realPending);
      }
    });

    it('keeps the version watch paused for an instance mounted during the request', async () => {
      getVersionMock.mockResolvedValueOnce(3).mockResolvedValueOnce(3).mockResolvedValue(4);
      askAssistantMock.mockReturnValue(new Promise(() => {}));

      const first = render(<AssistantPanel {...makeProps()} />);

      await screen.findByRole('textbox');
      await ask('x');
      first.unmount();

      render(<AssistantPanel {...makeProps()} />);
      await advance(10000);

      expect(getVersionMock).toHaveBeenCalled();
      expect(reload).not.toHaveBeenCalled();
    });

    it('shows the last result again after a remount without a new request', async () => {
      askAssistantMock.mockResolvedValue(response);

      const first = render(<AssistantPanel {...makeProps()} />);

      await screen.findByRole('textbox');
      await ask('x');
      await screen.findByText('Here you go');
      first.unmount();

      render(<AssistantPanel {...makeProps()} />);

      expect(screen.getByText('Here you go')).toBeTruthy();
      expect(screen.getByText('pmm_add_panel')).toBeTruthy();
      expect(askAssistantMock).toHaveBeenCalledTimes(1);
      expect(await screen.findByRole('textbox')).toBeTruthy();
    });

    it('clears the previous result on a new submit', async () => {
      askAssistantMock.mockResolvedValueOnce(response);
      render(<AssistantPanel {...makeProps()} />);
      await screen.findByRole('textbox');
      await ask('x');
      await screen.findByText('Here you go');

      askAssistantMock.mockReturnValueOnce(new Promise(() => {}));
      await ask('y');

      expect(screen.queryByText('Here you go')).toBeNull();
      expect(window.sessionStorage.getItem(`pmm-assistant-result:${homeUid}`)).toBeNull();
    });

    it('works when sessionStorage throws', async () => {
      const boom = () => {
        throw new Error('denied');
      };

      jest.spyOn(Storage.prototype, 'getItem').mockImplementation(boom);
      jest.spyOn(Storage.prototype, 'setItem').mockImplementation(boom);
      jest.spyOn(Storage.prototype, 'removeItem').mockImplementation(boom);

      try {
        askAssistantMock.mockResolvedValue(response);
        render(<AssistantPanel {...makeProps()} />);
        await screen.findByRole('textbox');
        await ask('x');

        expect(await screen.findByText('Here you go')).toBeTruthy();
      } finally {
        jest.restoreAllMocks();
      }
    });
  });
});
