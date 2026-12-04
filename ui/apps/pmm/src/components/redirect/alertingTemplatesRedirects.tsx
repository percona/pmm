import type { FC } from 'react';
import { Navigate, type RouteObject, useLocation } from 'react-router-dom';

// Keeps the query string, so links such as ?template=<name> survive the redirect.
const NavigateWithSearch: FC<{ to: string }> = ({ to }) => {
  const { search } = useLocation();
  return <Navigate to={{ pathname: to, search }} replace />;
};

// Legacy Grafana alert template paths, served by PMM UI; isMigratedPage keeps them out of the Grafana iframe.
export const alertingTemplatesRedirects: RouteObject[] = [
  {
    path: 'graph/alerting/alert-rule-templates',
    element: <NavigateWithSearch to="/alerting/alert-rule-templates" />,
  },
  {
    path: 'graph/alerting/new-from-template',
    element: <NavigateWithSearch to="/alerting/new-from-template" />,
  },
];
