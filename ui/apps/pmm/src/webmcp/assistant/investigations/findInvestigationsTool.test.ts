import { searchInvestigations } from 'api/assistant';
import { AxiosError, type AxiosResponse } from 'axios';
import { beforeEach, expect, it, vi } from 'vitest';
import { createFindInvestigationsTool } from './findInvestigationsTool';
import { INVESTIGATION } from './testInvestigation';

vi.mock('api/assistant');

const search = vi.mocked(searchInvestigations);
const { signal } = new AbortController();

const find = (input: Record<string, unknown>) =>
  createFindInvestigationsTool().execute(input, { signal } as never);

beforeEach(() => {
  search
    .mockReset()
    .mockResolvedValue({ investigations: [INVESTIGATION], totalItems: 8 });
});

it('gives the model the texts and a link, without who may read them', async () => {
  const { output, forModel } = await find({
    service_name: 'db1',
    search: '',
    status: null,
  });

  expect(search).toHaveBeenCalledExactlyOnceWith(
    { serviceName: 'db1', pageSize: 5 },
    signal
  );
  expect(output).toEqual({
    investigations: [
      {
        title: 'Slow orders on db1',
        status: 'open',
        service_names: ['db1'],
        author: 'admin',
        updated_at: '2026-12-30T14:10:00Z',
        summary: 'The join takes **2.3 s**.',
        root_cause: 'No index on `orders.customer_id`.',
        fix: INVESTIGATION.fix,
        link: '/assistant/investigations/i1',
      },
    ],
    page: { total: 8 },
  });
  expect(JSON.parse(forModel)).toEqual(output);
});

const timeline = [{ time: '2026-12-30T13:00:00Z', text: 'It got slow.' }];

it('gives the model the confidence and a short timeline', async () => {
  search.mockResolvedValue({
    investigations: [
      {
        ...INVESTIGATION,
        timeline,
        confidence: 'low',
        confidenceReason: 'x'.repeat(1000),
      },
      {
        ...INVESTIGATION,
        timeline: Array(2).fill({ ...timeline[0], text: 'x'.repeat(300) }),
      },
    ],
    totalItems: 2,
  });

  const { forModel } = await find({});

  const [first, second] = JSON.parse(forModel).investigations;
  expect(first).toMatchObject({
    confidence: 'low',
    confidence_reason: `${'x'.repeat(299)}…`,
    timeline,
  });
  expect(second).not.toHaveProperty('timeline');
  expect(second).not.toHaveProperty('confidence');
});

it('gives the model the name of the ticket, not its address', async () => {
  search.mockResolvedValue({
    investigations: [
      {
        ...INVESTIGATION,
        ticketId: 'INC0010023',
        ticketUrl: 'https://tickets.example.com/1',
      },
    ],
    totalItems: 1,
  });

  const { forModel } = await find({});

  expect(JSON.parse(forModel).investigations[0].ticket).toBe('INC0010023');
  expect(forModel).not.toContain('tickets.example.com');
});

it('leaves out texts that the user may not read any more', async () => {
  search.mockResolvedValue({
    investigations: [
      {
        ...INVESTIGATION,
        timeline,
        confidence: 'low',
        confidenceReason: 'A guess.',
        beyondAccess: true,
      },
    ],
    totalItems: 1,
  });

  const { forModel } = await find({});

  const [found] = JSON.parse(forModel).investigations;
  expect(found).toEqual({
    title: 'Slow orders on db1',
    status: 'open',
    service_names: ['db1'],
    author: 'admin',
    updated_at: '2026-12-30T14:10:00Z',
    confidence: 'low',
    note: expect.stringMatching(/^Its texts are left out: /),
    link: '/assistant/investigations/i1',
  });
});

it('cuts long texts', async () => {
  const long = 'x'.repeat(10_000);
  search.mockResolvedValue({
    investigations: Array.from({ length: 5 }, () => ({
      ...INVESTIGATION,
      summary: long,
      rootCause: long,
      fix: long,
    })),
    totalItems: 5,
  });

  const { forModel } = await find({});

  expect(forModel.length).toBeLessThan(17_000);
});

it('refuses other parameters and says why PMM Server failed', async () => {
  await expect(find({ status: 'closed' })).rejects.toThrow();
  expect(search).not.toHaveBeenCalled();

  search.mockRejectedValue(
    new AxiosError('failed', undefined, undefined, undefined, {
      status: 500,
      data: { message: 'Failed to look up your Access Roles.' },
    } as AxiosResponse)
  );
  await expect(find({})).rejects.toThrow(
    'Failed to look up your Access Roles.'
  );
});
