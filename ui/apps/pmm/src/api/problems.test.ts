import { beforeEach, describe, expect, it, vi } from 'vitest';
import { callMcpTool } from './mcp';
import { getProblems } from './problems';

vi.mock('./mcp');

const callMock = vi.mocked(callMcpTool);

describe('getProblems', () => {
  beforeEach(() => callMock.mockReset());

  it('reads the problems of a service', async () => {
    const { signal } = new AbortController();
    callMock.mockResolvedValue({
      text: '',
      structured: {
        problems: [
          {
            severity: 'warning',
            source: 'query',
            what: 'A query is slower',
            service_id: 's1',
            service_name: 'db1',
            node_name: 'node1',
            queryid: '-39',
            pmm_url: 'https://pmm.example.com/graph/d/pmm-qan',
          },
        ],
        page: { total: 7, limit: 1, offset: 0, truncated: true },
        skipped: [{ source: 'advisor', reason: 'it failed' }],
      },
    });

    await expect(
      getProblems({ serviceName: 'db1', limit: 1 }, signal)
    ).resolves.toEqual({
      problems: [
        {
          severity: 'warning',
          source: 'query',
          what: 'A query is slower',
          serviceName: 'db1',
          nodeName: 'node1',
          queryid: '-39',
          pmmUrl: 'https://pmm.example.com/graph/d/pmm-qan',
        },
      ],
      total: 7,
      skipped: [{ source: 'advisor', reason: 'it failed' }],
    });
    expect(callMock).toHaveBeenCalledExactlyOnceWith(
      'pmm_problems',
      { service_name: 'db1', limit: 1 },
      signal
    );
  });

  it('skips nothing when the server says nothing about it', async () => {
    callMock.mockResolvedValue({
      text: '',
      structured: { problems: [], page: { total: 0 } },
    });

    await expect(getProblems({ limit: 1 })).resolves.toEqual({
      problems: [],
      total: 0,
      skipped: [],
    });
  });

  it("fails with the tool's message, without its code", async () => {
    callMock.mockResolvedValue({
      error: 'not_found',
      retryable: false,
      message: 'error: not_found\nno service named db9',
    });

    await expect(getProblems({ limit: 1 })).rejects.toThrow(
      new Error('no service named db9')
    );
  });
});
