import { PMM_NEW_NAV_GRAFANA_PATH, PMM_NEW_NAV_PATH } from 'lib/constants';
import type { Path } from 'react-router-dom';

export const getLocationUrl = (location: Path) => {
  const pathname = location.pathname.startsWith('/pmm-ui')
    ? location.pathname.replace('/pmm-ui', PMM_NEW_NAV_PATH)
    : PMM_NEW_NAV_GRAFANA_PATH + location.pathname;

  return pathname + location.search + location.hash;
};

// Grafana paths whose pages PMM UI serves; the router redirects them
const MIGRATED_GRAFANA_PATHS = [
  '/graph/settings',
  '/graph/inventory',
  '/graph/edit-instance',
  '/graph/advisors',
  '/graph/pmm-database-checks',
  '/graph/alerting/alert-rule-templates',
  '/graph/alerting/new-from-template',
  '/graph/pmm-dump',
];

export const isMigratedPage = (src: string) =>
  MIGRATED_GRAFANA_PATHS.some((path) => src.includes(path));
