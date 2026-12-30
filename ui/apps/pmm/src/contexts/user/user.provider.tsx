import { FC, PropsWithChildren, useMemo } from 'react';
import { UserContext } from './user.context';
import {
  useCurrentUser,
  useCurrentUserOrgs,
  useHomeDashboardUrl,
  useUserInfo,
  useUserPreferences,
} from 'hooks/api/useUser';
import { getPerconaUser, isAuthorized } from './user.utils';
import { useAuth } from 'contexts/auth';

export const UserProvider: FC<PropsWithChildren> = ({ children }) => {
  const auth = useAuth();
  const userQuery = useCurrentUser({
    enabled: auth.isLoggedIn,
  });
  const userInfoQuery = useUserInfo({
    enabled: auth.isLoggedIn,
  });
  const orgsQuery = useCurrentUserOrgs({
    enabled: auth.isLoggedIn,
  });
  const preferencesQuery = useUserPreferences({
    enabled: auth.isLoggedIn,
  });
  const homeQuery = useHomeDashboardUrl({
    enabled: auth.isLoggedIn,
  });
  const user = useMemo(() => {
    if (
      !auth.isLoggedIn ||
      !userQuery.data ||
      !orgsQuery.data ||
      !userInfoQuery.data ||
      !preferencesQuery.data ||
      homeQuery.isPending
    ) {
      return;
    }

    return getPerconaUser(
      userQuery.data,
      orgsQuery.data,
      userInfoQuery.data,
      preferencesQuery.data,
      isAuthorized(userQuery.error),
      homeQuery.data
    );
  }, [
    auth.isLoggedIn,
    userQuery,
    orgsQuery,
    userInfoQuery,
    preferencesQuery,
    homeQuery,
  ]);

  return (
    <UserContext.Provider
      value={{
        isLoading:
          userQuery.isLoading ||
          orgsQuery.isLoading ||
          userInfoQuery.isLoading ||
          preferencesQuery.isLoading ||
          homeQuery.isLoading,
        user,
      }}
    >
      {children}
    </UserContext.Provider>
  );
};
