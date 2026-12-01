import { act, render, waitFor } from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import { AuthContext } from 'contexts/auth';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { EnsureHome } from './EnsureHome';

const { ensureHome } = vi.hoisted(() => ({ ensureHome: vi.fn() }));

vi.mock('api/home', () => ({ ensureHome }));

const renderEnsureHome = (isLoggedIn: boolean, client = new QueryClient()) => {
  const ui = (loggedIn: boolean) =>
    wrapWithQueryProvider(
      <AuthContext.Provider
        value={{ isLoading: false, isLoggedIn: loggedIn, isAnonymous: false }}
      >
        <EnsureHome />
      </AuthContext.Provider>,
      client
    );
  const view = render(ui(isLoggedIn));
  return {
    ...view,
    rerenderAs: (loggedIn: boolean) => view.rerender(ui(loggedIn)),
  };
};

describe('EnsureHome', () => {
  beforeEach(() => {
    ensureHome.mockReset();
  });

  it('ensures the home once per login', async () => {
    ensureHome.mockResolvedValue({ uid: 'pmm-home-u7', url: '/graph/d/x' });
    const { rerenderAs } = renderEnsureHome(true);

    await waitFor(() => expect(ensureHome).toHaveBeenCalledTimes(1));
    rerenderAs(true);
    await act(async () => {});

    expect(ensureHome).toHaveBeenCalledTimes(1);
  });

  it('ensures again after a logout and login', async () => {
    ensureHome.mockResolvedValue({ uid: 'pmm-home-u7', url: '/graph/d/x' });
    const { rerenderAs } = renderEnsureHome(true);
    await waitFor(() => expect(ensureHome).toHaveBeenCalledTimes(1));

    rerenderAs(false);
    rerenderAs(true);

    await waitFor(() => expect(ensureHome).toHaveBeenCalledTimes(2));
  });

  it('does nothing when logged out', async () => {
    renderEnsureHome(false);
    await act(async () => {});

    expect(ensureHome).not.toHaveBeenCalled();
  });

  it('invalidates the user preferences on success', async () => {
    ensureHome.mockResolvedValue({ uid: 'pmm-home-u7', url: '/graph/d/x' });
    const client = new QueryClient();
    const spy = vi.spyOn(client, 'invalidateQueries');
    renderEnsureHome(true, client);

    await waitFor(() =>
      expect(spy).toHaveBeenCalledWith({ queryKey: ['user:preferences'] })
    );
  });

  it('ignores a 403 without retrying', async () => {
    ensureHome.mockRejectedValue({ response: { status: 403 } });
    const client = new QueryClient();
    const spy = vi.spyOn(client, 'invalidateQueries');
    const { rerenderAs } = renderEnsureHome(true, client);

    await waitFor(() => expect(ensureHome).toHaveBeenCalledTimes(1));
    rerenderAs(true);
    await act(async () => {});

    expect(ensureHome).toHaveBeenCalledTimes(1);
    expect(spy).not.toHaveBeenCalled();
  });
});
