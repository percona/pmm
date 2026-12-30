import { useSettings } from 'contexts/settings';
import { useUser } from 'contexts/user';

const PMM_HOME_DASHBOARD = /\/d\/pmm-home(\/|$)/;

// Whether PMM opens on its own Home instead of the Grafana home dashboard: not for a user who has another home dashboard,
// also from a team or the organization. False until PMM Server has answered, and when it can't answer.
export const useNativeHome = (): boolean => {
  const { user } = useUser();
  const { settings } = useSettings();
  const { preferences, homeDashboardUrl } = user ?? {};

  return (
    !!settings?.mcpEnabled &&
    !preferences?.homeDashboardUID &&
    homeDashboardUrl !== undefined &&
    (!homeDashboardUrl || PMM_HOME_DASHBOARD.test(homeDashboardUrl))
  );
};
