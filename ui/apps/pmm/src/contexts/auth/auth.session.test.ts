import {
  AxiosError,
  type AxiosResponse,
  type InternalAxiosRequestConfig,
} from 'axios';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { grafanaApi } from 'api/api';
import { ROTATE_TOKEN_URL } from 'api/auth';
import { establishClientSession } from './auth.clientSession';
import { checkSession } from './auth.session';
import type * as AuthUtils from './auth.utils';
// registers the 401 interceptor, so the test sees the requests it would add
import 'api/api.interceptors';

const { redirectToLogin } = vi.hoisted(() => ({
  redirectToLogin: vi.fn(),
}));

vi.mock('contexts/auth/auth.utils', async (importOriginal) => ({
  ...(await importOriginal<typeof AuthUtils>()),
  redirectToLogin,
}));

vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));

interface StubbedResponse {
  status: number;
  data?: unknown;
}

const originalAdapter = grafanaApi.defaults.adapter;

const respond = (
  config: InternalAxiosRequestConfig,
  { status, data = {} }: StubbedResponse
) => {
  const response = {
    data,
    status,
    statusText: '',
    headers: {},
    config,
  } as AxiosResponse;

  if (status >= 400) {
    return Promise.reject(
      new AxiosError(
        `Request failed with status code ${status}`,
        String(status),
        config,
        {},
        response
      )
    );
  }

  return Promise.resolve(response);
};

/** Answers the rotation and GET /user, and records every request made. */
const stubGrafana = (rotate: StubbedResponse, user: StubbedResponse) => {
  const urls: Array<string | undefined> = [];

  grafanaApi.defaults.adapter = (config) => {
    urls.push(config.url);
    return respond(config, config.url === ROTATE_TOKEN_URL ? rotate : user);
  };

  return urls;
};

// GET /api/user as Grafana answers it for a user signed in by the auth proxy
const proxyUser = {
  id: 2,
  login: 'demo',
  orgId: 1,
  isExternal: true,
  authLabels: ['Auth Proxy'],
};

// GET /api/user as Grafana answers it for an anonymous visitor: a profile without a user id
const anonymousVisitor = { orgId: 1, login: '', uid: 'anonymous:0' };

describe('checkSession', () => {
  beforeEach(() => {
    // the tab was signed in before, so a refused rotation in the interceptor would go to login
    establishClientSession();
  });

  afterEach(() => {
    grafanaApi.defaults.adapter = originalAdapter;
    localStorage.clear();
    vi.clearAllMocks();
  });

  it('returns the rotation result and does not ask for the user', async () => {
    const urls = stubGrafana({ status: 200, data: {} }, { status: 200 });

    await expect(checkSession()).resolves.toEqual({});

    expect(urls).toEqual([ROTATE_TOKEN_URL]);
  });

  it('treats a user signed in by the auth proxy as signed in', async () => {
    const urls = stubGrafana({ status: 401 }, { status: 200, data: proxyUser });

    await expect(checkSession()).resolves.toMatchObject({ id: 2 });

    expect(urls).toEqual([ROTATE_TOKEN_URL, '/user']);
    expect(redirectToLogin).not.toHaveBeenCalled();
  });

  it('keeps an anonymous visitor signed out', async () => {
    stubGrafana({ status: 401 }, { status: 200, data: anonymousVisitor });

    await expect(checkSession()).rejects.toMatchObject({
      config: { url: ROTATE_TOKEN_URL },
      response: { status: 401 },
    });
  });

  it('reports the refused rotation when the user lookup is refused too', async () => {
    const urls = stubGrafana({ status: 401 }, { status: 401 });

    await expect(checkSession()).rejects.toMatchObject({
      config: { url: ROTATE_TOKEN_URL },
      response: { status: 401 },
    });

    // a 401 on the lookup must not start another rotation, or a redirect to login
    expect(urls).toEqual([ROTATE_TOKEN_URL, '/user']);
    expect(redirectToLogin).not.toHaveBeenCalled();
  });

  it('does not ask for the user when the rotation fails for another reason', async () => {
    const urls = stubGrafana({ status: 502 }, { status: 200, data: proxyUser });

    await expect(checkSession()).rejects.toMatchObject({
      response: { status: 502 },
    });

    expect(urls).toEqual([ROTATE_TOKEN_URL]);
  });
});
