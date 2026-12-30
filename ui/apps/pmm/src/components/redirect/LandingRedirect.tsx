import { useUser } from 'contexts/user';
import { isFirstLogin } from 'hooks/useFirstLoginRedirect';
import { useNativeHome } from 'hooks/useNativeHome';
import { HOME_PATH, PMM_NEW_NAV_GRAFANA_PATH } from 'lib/constants';
import { Navigate, useLocation, useNavigationType } from 'react-router-dom';

// For / and for /graph, where a login ends. HomePage only leaves for /graph while the MCP endpoint is off, so the two
// never send the user back and forth.
const LandingRedirect = () => {
  const { user } = useUser();
  const isNativeHome = useNativeHome();
  const { pathname, search } = useLocation();
  // POP is also the type of the location that PMM was opened on.
  const isPop = useNavigationType() === 'POP';

  if (pathname === '/') {
    return (
      <Navigate
        to={isNativeHome ? HOME_PATH : PMM_NEW_NAV_GRAFANA_PATH}
        replace
      />
    );
  }

  // useFirstLoginRedirect is about to leave for the welcome page.
  const isWelcomeNext = isPop && !!user && isFirstLogin(user.id);

  // With parameters, such as an organization or a time range, /graph asks for Grafana.
  return isNativeHome && !search && !isWelcomeNext ? (
    <Navigate to={HOME_PATH} replace />
  ) : null;
};

export default LandingRedirect;
