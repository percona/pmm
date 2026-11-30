import { describe, expect, it } from 'vitest';
import {
  describeView,
  isGrafanaPath,
  qanQueryPath,
  toRouterPath,
} from './uiState';

describe('describeView', () => {
  it('reads the selected query on Query Analytics', () => {
    const view = describeView(
      '/graph/d/pmm-qan/pmm-query-analytics',
      '?from=now-6h&to=now&var-service_name=db1&var-service_name=db2&filter_by=ABC&query_selected=true&details_tab=explain',
      'PMM Query Analytics'
    );

    expect(view).toEqual({
      path: '/graph/d/pmm-qan/pmm-query-analytics?from=now-6h&to=now&var-service_name=db1&var-service_name=db2&filter_by=ABC&query_selected=true&details_tab=explain',
      title: 'PMM Query Analytics',
      page: 'qan',
      dashboard_uid: 'pmm-qan',
      time_range: { from: 'now-6h', to: 'now' },
      variables: { service_name: ['db1', 'db2'] },
      qan: {
        selected_queryid: 'ABC',
        details_tab: 'explain',
        group_by: undefined,
        order_by: undefined,
      },
    });
  });

  it('reports no selected query until one is selected', () => {
    const view = describeView(
      '/graph/d/pmm-qan/pmm-query-analytics',
      '?filter_by=ABC',
      ''
    );
    expect(view.qan?.selected_queryid).toBeUndefined();
  });

  it('describes a dashboard', () => {
    const view = describeView(
      '/graph/d/mysql-instance-summary/mysql-instance-summary',
      '?from=1700000000000&to=1700003600000',
      'MySQL Instance Summary'
    );
    expect(view).toMatchObject({
      page: 'dashboard',
      dashboard_uid: 'mysql-instance-summary',
      time_range: { from: '1700000000000', to: '1700003600000' },
      variables: {},
    });
    expect(view.qan).toBeUndefined();
  });

  it('describes a native PMM page', () => {
    expect(describeView('/inventory/services', '', 'Inventory')).toMatchObject({
      page: 'pmm',
      dashboard_uid: undefined,
      time_range: undefined,
    });
  });
});

describe('toRouterPath', () => {
  it('keeps a PMM path', () => {
    expect(toRouterPath('/graph/d/pmm-qan/x?from=now-1h')).toBe(
      '/graph/d/pmm-qan/x?from=now-1h'
    );
  });

  it('keeps only the path of a pmm_url, whatever its host', () => {
    expect(
      toRouterPath('https://pmm.example.com/graph/d/pmm-qan/x?filter_by=A#t')
    ).toBe('/graph/d/pmm-qan/x?filter_by=A#t');
  });

  it('strips the /pmm-ui basename', () => {
    expect(toRouterPath('/pmm-ui/inventory/services')).toBe(
      '/inventory/services'
    );
    expect(toRouterPath('/pmm-ui')).toBe('/');
  });

  it('refuses to sign the user out', () => {
    expect(toRouterPath('/graph/logout')).toBeNull();
    expect(toRouterPath('https://evil.example/graph/logout?x=1')).toBeNull();
  });

  it('refuses other schemes', () => {
    expect(toRouterPath('javascript:alert(1)')).toBeNull();
    expect(toRouterPath('data:text/html,hi')).toBeNull();
  });
});

describe('qanQueryPath', () => {
  it('selects the query in QAN as the server links do', () => {
    const path = qanQueryPath({
      queryid: '-42',
      from: 'now-12h',
      to: 'now',
      serviceName: 'pg 1',
      detailsTab: 'explain',
    });
    const [pathname, search] = path.split('?');
    expect(pathname).toBe('/graph/d/pmm-qan/pmm-query-analytics');
    expect(Object.fromEntries(new URLSearchParams(search))).toEqual({
      from: 'now-12h',
      to: 'now',
      'var-service_name': 'pg 1',
      filter_by: '-42',
      query_selected: 'true',
      details_tab: 'explain',
    });
    expect(describeView(pathname, `?${search}`, '').qan?.selected_queryid).toBe(
      '-42'
    );
  });

  it('leaves out the optional service and tab', () => {
    expect(qanQueryPath({ queryid: '7', from: '1', to: '2' })).toBe(
      '/graph/d/pmm-qan/pmm-query-analytics?from=1&to=2&filter_by=7&query_selected=true'
    );
  });
});

describe('isGrafanaPath', () => {
  it('matches Grafana paths only', () => {
    expect(isGrafanaPath('/graph')).toBe(true);
    expect(isGrafanaPath('/graph/d/x')).toBe(true);
    expect(isGrafanaPath('/graphs')).toBe(false);
    expect(isGrafanaPath('/inventory')).toBe(false);
  });
});
