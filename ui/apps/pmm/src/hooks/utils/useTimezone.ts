import { useUser } from 'contexts/user/user.hooks';

export const useTimezone = () => {
  const { user } = useUser();
  // An unset preference follows Grafana's default timezone, the browser's
  return (
    user?.preferences?.timezone ||
    Intl.DateTimeFormat().resolvedOptions().timeZone
  );
};
