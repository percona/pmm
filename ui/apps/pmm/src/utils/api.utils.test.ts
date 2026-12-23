import { AxiosError, AxiosHeaders } from 'axios';
import { getApiErrorMessage } from './api.utils';

const axiosError = (data?: { message?: string }) =>
  new AxiosError(
    'Request failed with status code 400',
    'ERR_BAD_REQUEST',
    undefined,
    undefined,
    {
      data,
      status: 400,
      statusText: 'Bad Request',
      headers: {},
      config: { headers: new AxiosHeaders() },
    }
  );

describe('getApiErrorMessage', () => {
  it("returns the server's message", () => {
    expect(
      getApiErrorMessage(axiosError({ message: 'Bad template.' }), 'fallback')
    ).toBe('Bad template.');
  });

  it("falls back to axios' message when the server sends none", () => {
    expect(getApiErrorMessage(axiosError(), 'fallback')).toBe(
      'Request failed with status code 400'
    );
  });

  it('returns the fallback for other errors', () => {
    expect(getApiErrorMessage(new Error('boom'), 'fallback')).toBe('fallback');
  });
});
