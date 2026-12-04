import { act, renderHook, waitFor } from '@testing-library/react';
import { AssistantRequest, StreamEvent, View } from 'types/home.types';
import { STOPPED_EARLY, useAssistantStream } from './useAssistantStream';

const streamAssistant = vi.fn();

vi.mock('api/home.stream', () => ({
  streamAssistant: (...args: unknown[]) => streamAssistant(...args),
}));

const view = (title: string): View => ({
  title,
  blocks: [{ id: 'b1', type: 'text', text: title }],
});

const at = new Date('2026-01-01T12:00:00Z');

type Handler = (
  body: AssistantRequest,
  onEvent: (e: StreamEvent) => void,
  signal: AbortSignal
) => Promise<void>;

const finishing =
  (title: string, text: string): Handler =>
  async (_body, onEvent) => {
    onEvent({ type: 'view', view: view(title) });
    onEvent({ type: 'message', text });
    onEvent({ type: 'done', view: view(title) });
  };

describe('useAssistantStream', () => {
  beforeEach(() => {
    streamAssistant.mockReset();
  });

  it('sends the page range, the current view and the last 6 turns', async () => {
    const { result } = renderHook(() => useAssistantStream());

    for (let i = 1; i <= 7; i++) {
      streamAssistant.mockImplementationOnce(finishing(`v${i}`, `m${i}`));
      act(() => result.current.ask(`q${i}`, '1h', at));
      await waitFor(() => expect(result.current.status).toBe('done'));
    }

    streamAssistant.mockImplementationOnce(finishing('v8', 'm8'));
    act(() => result.current.ask('q8', '6h', at));
    await waitFor(() => expect(result.current.status).toBe('done'));

    const body = streamAssistant.mock.calls[7][0] as AssistantRequest;
    expect(body.prompt).toBe('q8');
    expect(body.range).toEqual({
      expr: '6h',
      from: new Date(at.getTime() - 6 * 3600000).toISOString(),
      to: at.toISOString(),
    });
    expect(body.view).toEqual(view('v7'));
    expect(body.turns).toEqual(
      [2, 3, 4, 5, 6, 7].map((i) => ({ prompt: `q${i}`, message: `m${i}` }))
    );
  });

  it('cuts a long final message to what the server takes in a turn', async () => {
    const { result } = renderHook(() => useAssistantStream());

    streamAssistant.mockImplementationOnce(finishing('v1', 'é'.repeat(2500)));
    act(() => result.current.ask('q1', '1h', at));
    await waitFor(() => expect(result.current.status).toBe('done'));

    streamAssistant.mockImplementationOnce(finishing('v2', 'm2'));
    act(() => result.current.ask('q2', '1h', at));
    await waitFor(() => expect(streamAssistant).toHaveBeenCalledTimes(2));

    const body = streamAssistant.mock.calls[1][0] as AssistantRequest;
    expect(body.turns).toEqual([{ prompt: 'q1', message: 'é'.repeat(2000) }]);
  });

  it('aborts the previous stream when asking again', () => {
    streamAssistant.mockImplementation(() => new Promise(() => {}));
    const { result } = renderHook(() => useAssistantStream());

    act(() => result.current.ask('first', '1h', at));
    const firstSignal = streamAssistant.mock.calls[0][2] as AbortSignal;
    expect(firstSignal.aborted).toBe(false);

    act(() => result.current.ask('second', '1h', at));
    expect(firstSignal.aborted).toBe(true);
    expect((streamAssistant.mock.calls[1][2] as AbortSignal).aborted).toBe(
      false
    );
  });

  it('keeps the view when stopped', async () => {
    streamAssistant.mockImplementation(async (_body, onEvent) => {
      onEvent({ type: 'view', view: view('partial') });
      await new Promise(() => {});
    });
    const { result } = renderHook(() => useAssistantStream());

    act(() => result.current.ask('q', '1h', at));
    await waitFor(() => expect(result.current.view?.title).toBe('partial'));

    act(() => result.current.stop());

    expect(result.current.status).toBe('stopped');
    expect(result.current.view?.title).toBe('partial');
  });

  it('keeps the last complete view on error and shows the message', async () => {
    const { result } = renderHook(() => useAssistantStream(view('before')));

    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'message', text: 'I could not build it' });
      onEvent({ type: 'error', error: 'no block was built' });
    });
    act(() => result.current.ask('q', '1h', at));

    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.view?.title).toBe('before');
    expect(result.current.message).toBe('I could not build it');
    expect(result.current.error).toBe('no block was built');
  });

  it('restores the earlier view when an error follows a view event', async () => {
    const { result } = renderHook(() => useAssistantStream(view('before')));

    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'view', view: { title: 'Half built', blocks: [] } });
      onEvent({ type: 'error', error: 'The assistant did not build a page.' });
    });
    act(() => result.current.ask('q', '1h', at));

    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.view).toEqual(view('before'));
  });

  it('reports a stream that ends without a final event as an error', async () => {
    const { result } = renderHook(() => useAssistantStream(view('before')));

    streamAssistant.mockImplementationOnce(async (_body, onEvent) => {
      onEvent({ type: 'view', view: view('half') });
    });
    act(() => result.current.ask('q', '1h', at));

    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.error).toBe(STOPPED_EARLY);
    expect(result.current.view).toEqual(view('before'));
  });

  it('reports a failed request as an error', async () => {
    streamAssistant.mockRejectedValueOnce(new Error('MCP is disabled'));
    const { result } = renderHook(() => useAssistantStream());

    act(() => result.current.ask('q', '1h', at));

    await waitFor(() => expect(result.current.status).toBe('error'));
    expect(result.current.error).toBe('MCP is disabled');
  });
});
