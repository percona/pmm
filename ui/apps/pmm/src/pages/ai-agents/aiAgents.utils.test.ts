import { Messages } from './AiAgentsPage.messages';
import {
  formatToolCall,
  formatUsd,
  governanceErrorMessage,
  isValidRcaWindow,
  scoreColor,
} from './aiAgents.utils';

const axiosError = (status?: number, data?: unknown) => ({
  isAxiosError: true,
  response: status === undefined ? undefined : { status, data },
});

describe('governanceErrorMessage', () => {
  it.each([undefined, 502, 503, 504])(
    'calls the service unreachable on %s',
    (status) => {
      expect(governanceErrorMessage(axiosError(status, '<html/>'))).toBe(
        Messages.errors.unreachable
      );
    }
  );

  it("prefers FastAPI's detail, then nginx's message", () => {
    expect(
      governanceErrorMessage(axiosError(409, { detail: 'already approved' }))
    ).toBe('already approved');
    expect(
      governanceErrorMessage(
        axiosError(403, { code: 7, error: 'Access denied', message: 'Denied' })
      )
    ).toBe('Denied');
  });

  it('falls back to a generic message', () => {
    expect(governanceErrorMessage(axiosError(422, { detail: [] }))).toBe(
      Messages.errors.generic
    );
    expect(governanceErrorMessage(new Error('boom'))).toBe(
      Messages.errors.generic
    );
  });
});

describe('formatToolCall', () => {
  it('writes the call as the agent made it', () => {
    expect(
      formatToolCall('create_index', { table: 'orders', column: 'id', n: 2 })
    ).toBe('create_index(table=orders, column=id, n=2)');
    expect(formatToolCall('top_queries', {})).toBe('top_queries()');
  });
});

describe('formatUsd', () => {
  it('rounds to the given digits and marks a missing value', () => {
    expect(formatUsd(0.123456, 4)).toBe('0.1235');
    expect(formatUsd(null, 2)).toBe('n/a');
  });
});

describe('scoreColor', () => {
  it('colours a score by threshold', () => {
    expect(scoreColor(80)).toBe('success');
    expect(scoreColor(79)).toBe('warning');
    expect(scoreColor(50)).toBe('warning');
    expect(scoreColor(49)).toBe('error');
  });
});

describe('isValidRcaWindow', () => {
  it('accepts whole minutes up to a day', () => {
    expect(isValidRcaWindow(1)).toBe(true);
    expect(isValidRcaWindow(1440)).toBe(true);
    expect(isValidRcaWindow(0)).toBe(false);
    expect(isValidRcaWindow(1441)).toBe(false);
    expect(isValidRcaWindow(1.5)).toBe(false);
    expect(isValidRcaWindow(Number.NaN)).toBe(false);
  });
});
