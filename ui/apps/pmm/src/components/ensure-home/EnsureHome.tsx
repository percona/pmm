import { useQueryClient } from '@tanstack/react-query';
import { useAuth } from 'contexts/auth';
import { useEnsureHome } from 'hooks/api/useHome';
import { USER_PREFERENCES_QUERY_KEY } from 'hooks/api/useUser';
import { FC, useEffect, useRef } from 'react';

// Creates the user's personal Home once per login; failures (such as a
// Viewer's 403) are ignored so they never block the app.
export const EnsureHome: FC = () => {
  const { isLoggedIn } = useAuth();
  const queryClient = useQueryClient();
  const { mutate } = useEnsureHome({
    retry: false,
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: USER_PREFERENCES_QUERY_KEY }),
    onError: () => {},
  });
  const ensuredRef = useRef(false);

  useEffect(() => {
    if (!isLoggedIn) {
      ensuredRef.current = false;
      return;
    }

    if (ensuredRef.current) {
      return;
    }

    ensuredRef.current = true;
    mutate();
  }, [isLoggedIn, mutate]);

  return null;
};
