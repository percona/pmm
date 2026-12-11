import type { FC } from 'react';
import { Navigate, type RouteObject, useLocation } from 'react-router-dom';
import {
  PMM_ALERTING_NEW_FROM_TEMPLATE_PATH,
  PMM_ALERTING_TEMPLATES_PATH,
} from 'lib/constants';

// Keeps the query string, so links such as ?template=<name> survive the redirect.
const NavigateWithSearch: FC<{ to: string }> = ({ to }) => {
  const { search } = useLocation();
  return <Navigate to={{ pathname: to, search }} replace />;
};

// Legacy Grafana alert template paths, served by PMM UI; isMigratedPage keeps them out of the Grafana iframe.
export const alertingTemplatesRedirects: RouteObject[] = [
  {
    path: 'graph/alerting/alert-rule-templates',
    element: <NavigateWithSearch to={PMM_ALERTING_TEMPLATES_PATH} />,
  },
  {
    path: 'graph/alerting/new-from-template',
    element: <NavigateWithSearch to={PMM_ALERTING_NEW_FROM_TEMPLATE_PATH} />,
  },
];
