import { getActionResult, startPTSummaryAction } from './PTSummary.service';
import { DatasourceType } from './PTSummary.types';

jest.mock('@grafana/runtime', () => ({
  getTemplateSrv: () => ({
    replace: (target: string) =>
      ({
        $node_id: 'node-1',
        $service_name: 'svc-name',
        $service_id: 'svc-id',
        $custom: 'custom-1',
      })[target],
  }),
}));

interface FakeResponse {
  ok: boolean;
  status: number;
  statusText: string;
  json: () => Promise<unknown>;
}

const ok = (body: unknown): FakeResponse => ({
  ok: true,
  status: 200,
  statusText: 'OK',
  json: () => Promise.resolve(body),
});

const failed = (
  status: number,
  statusText: string,
  body?: unknown
): FakeResponse => ({
  ok: false,
  status,
  statusText,
  json: () =>
    body === undefined
      ? Promise.reject(new SyntaxError('Unexpected token <'))
      : Promise.resolve(body),
});

const fetchMock = jest.fn<Promise<FakeResponse>, [string, RequestInit?]>();

beforeEach(() => {
  fetchMock.mockReset();
  global.fetch = fetchMock as unknown as typeof fetch;
});

describe('startPTSummaryAction', () => {
  it('starts the node action', async () => {
    fetchMock.mockResolvedValueOnce(
      ok({ action_id: 'a1', pmm_agent_id: 'p1' })
    );

    await expect(startPTSummaryAction(DatasourceType.node)).resolves.toBe('a1');

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith('/v1/actions:startNodeAction', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ node_id: 'node-1' }),
    });
  });

  it.each([
    [DatasourceType.mysql, 'pt_mysql_summary'],
    [DatasourceType.postgresql, 'pt_postgres_summary'],
    [DatasourceType.mongodb, 'pt_mongodb_summary'],
  ])('starts the %s service action for $service_id', async (type, key) => {
    fetchMock.mockResolvedValueOnce(
      ok({ [key]: { action_id: `${type}-action`, pmm_agent_id: 'p1' } })
    );

    await expect(startPTSummaryAction(type)).resolves.toBe(`${type}-action`);

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith(
      '/v1/actions:startServiceAction',
      expect.objectContaining({
        method: 'POST',
        credentials: 'same-origin',
        body: JSON.stringify({ [key]: { service_id: 'svc-id' } }),
      })
    );
  });

  it('resolves a custom variable name', async () => {
    fetchMock.mockResolvedValueOnce(
      ok({ pt_mysql_summary: { action_id: 'a1', pmm_agent_id: 'p1' } })
    );

    await startPTSummaryAction(DatasourceType.mysql, 'custom');

    expect(fetchMock).toHaveBeenCalledWith(
      '/v1/actions:startServiceAction',
      expect.objectContaining({
        body: JSON.stringify({ pt_mysql_summary: { service_id: 'custom-1' } }),
      })
    );
  });

  it('rejects with the server message', async () => {
    fetchMock.mockResolvedValueOnce(
      failed(404, 'Not Found', { message: 'Service not found' })
    );

    await expect(startPTSummaryAction(DatasourceType.mysql)).rejects.toThrow(
      new Error('Service not found')
    );
  });

  it('rejects with the status text when the body is not JSON', async () => {
    fetchMock.mockResolvedValueOnce(failed(502, 'Bad Gateway'));

    await expect(startPTSummaryAction(DatasourceType.node)).rejects.toThrow(
      new Error('Bad Gateway')
    );
  });

  it('rejects with the status code when there is no status text', async () => {
    fetchMock.mockResolvedValueOnce(failed(502, ''));

    await expect(startPTSummaryAction(DatasourceType.node)).rejects.toThrow(
      new Error('HTTP 502')
    );
  });
});

describe('getActionResult', () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it('returns the output when the first poll is done', async () => {
    fetchMock.mockResolvedValueOnce(
      ok({ action_id: 'a1', output: 'out', done: true })
    );

    await expect(getActionResult('a1')).resolves.toEqual({
      value: 'out',
      error: '',
    });

    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledWith('/v1/actions/a1', {
      method: 'GET',
      credentials: 'same-origin',
    });
  });

  it('waits 500 ms, then 1000 ms, between polls', async () => {
    fetchMock
      .mockResolvedValueOnce(ok({ done: false }))
      .mockResolvedValueOnce(ok({ done: false }))
      .mockResolvedValueOnce(ok({ output: 'out', done: true }));

    const result = getActionResult('a1');

    await jest.advanceTimersByTimeAsync(499);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    await jest.advanceTimersByTimeAsync(1);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await jest.advanceTimersByTimeAsync(999);
    expect(fetchMock).toHaveBeenCalledTimes(2);
    await jest.advanceTimersByTimeAsync(1);
    expect(fetchMock).toHaveBeenCalledTimes(3);
    await expect(result).resolves.toEqual({ value: 'out', error: '' });
  });

  it('returns the action error', async () => {
    fetchMock.mockResolvedValueOnce(
      ok({ output: '', done: true, error: 'boom' })
    );

    await expect(getActionResult('a1')).resolves.toEqual({
      value: '',
      error: 'boom',
    });
  });

  it('gives up after 10 polls', async () => {
    fetchMock.mockResolvedValue(ok({ done: false }));

    const result = getActionResult('a1');
    await jest.runAllTimersAsync();

    await expect(result).resolves.toEqual({
      value: null,
      error: 'Unknown error',
    });
    expect(fetchMock).toHaveBeenCalledTimes(10);
  });

  it('counts a failed poll as an attempt and keeps polling', async () => {
    fetchMock
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValueOnce(ok({ output: 'out', done: true }));

    const result = getActionResult('a1');
    await jest.runAllTimersAsync();

    await expect(result).resolves.toEqual({ value: 'out', error: '' });
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('returns the last poll error after 10 failed polls', async () => {
    fetchMock.mockRejectedValue(new TypeError('Failed to fetch'));

    const result = getActionResult('a1');
    await jest.runAllTimersAsync();

    await expect(result).resolves.toEqual({
      value: null,
      error: 'Failed to fetch',
    });
    expect(fetchMock).toHaveBeenCalledTimes(10);
  });

  it('retries a server error and returns its message', async () => {
    fetchMock.mockResolvedValue(
      failed(503, 'Service Unavailable', { message: 'Try again later' })
    );

    const result = getActionResult('a1');
    await jest.runAllTimersAsync();

    await expect(result).resolves.toEqual({
      value: null,
      error: 'Try again later',
    });
    expect(fetchMock).toHaveBeenCalledTimes(10);
  });

  it('returns the unknown error when the last poll is not done after an earlier failure', async () => {
    fetchMock
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValue(ok({ done: false }));

    const result = getActionResult('a1');
    await jest.runAllTimersAsync();

    await expect(result).resolves.toEqual({
      value: null,
      error: 'Unknown error',
    });
    expect(fetchMock).toHaveBeenCalledTimes(10);
  });

  it.each([
    [401, 'Unauthorized', 'Unauthorized'],
    [403, 'Forbidden', 'Access denied'],
    [404, 'Not Found', "ActionResult with ID 'a1' not found."],
  ])(
    'stops polling on %i and returns the server message',
    async (status, statusText, message) => {
      fetchMock.mockResolvedValue(failed(status, statusText, { message }));

      const result = getActionResult('a1');
      await jest.runAllTimersAsync();

      await expect(result).resolves.toEqual({ value: null, error: message });
      expect(fetchMock).toHaveBeenCalledTimes(1);
    }
  );
});
