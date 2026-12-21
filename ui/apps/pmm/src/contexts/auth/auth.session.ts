import { type AxiosError, HttpStatusCode } from 'axios';
import { rotateToken } from 'api/auth';
import { getCurrentUser } from 'api/user';

/**
 * Checks whether the caller is signed in by rotating the Grafana session token.
 *
 * Grafana's auth proxy signs the user in from a request header on every request and issues no
 * session token, so the rotation answers 401 to a signed-in user. On a 401, ask Grafana who the
 * caller is before treating them as signed out: a signed-in user has a user id, an anonymous
 * visitor has none.
 */
export const checkSession = async (): Promise<unknown> => {
  try {
    return await rotateToken();
  } catch (error) {
    if (
      (error as AxiosError).response?.status !== HttpStatusCode.Unauthorized
    ) {
      throw error;
    }

    // A 401 here means signed out; it must not start another rotation.
    const user = await getCurrentUser({ authRetried: true }).catch(
      () => undefined
    );

    if (!user?.id) {
      throw error;
    }

    return user;
  }
};
