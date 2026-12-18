import { isMigratedPage } from './grafana.utils';

describe('isMigratedPage', () => {
  it.each([
    '/graph/settings/advanced-settings',
    '/graph/advisors',
    '/graph/advisors/insights',
    '/graph/pmm-database-checks/failed-checks',
    '/graph/alerting/alert-rule-templates',
    '/graph/alerting/new-from-template?template=pmm_mysql_down',
    '/graph/pmm-dump',
    '/graph/pmm-dump/new',
  ])('treats %s as migrated', (src) => {
    expect(isMigratedPage(src)).toBe(true);
  });

  it('leaves Grafana pages in the iframe', () => {
    expect(isMigratedPage('/graph/d/pmm-home/home-dashboard')).toBe(false);
  });
});
