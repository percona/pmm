"""Contract for drill-down from the MongoDB status panels.

Status grids and timelines link each member to its MongoDB Instance Summary, or to its
ReplSet Summary when PMM can't match the member to a service.
"""
import glob
import json
import os
import re
import unittest
from urllib.parse import quote

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), '..', '..'))
DASH_DIR = os.path.join(REPO, 'dashboards', 'dashboards')
MONGO_DIR = os.path.join(DASH_DIR, 'MongoDB')

INSTANCE_SUMMARY = '/graph/d/mongodb-instance-summary/mongodb-instance-summary'
REPLSET_SUMMARY = '/graph/d/mongodb-replicaset-summary/mongodb-replset-summary'
GRID_TO_INSTANCE = INSTANCE_SUMMARY + '?from=$__from&to=$__to&var-service_name=${__cell_name}'
GRID_TO_INSTANCE_BY_CAPTURE = INSTANCE_SUMMARY + '?from=$__from&to=$__to&var-service_name=${1}'
GRID_TO_REPLSET_BY_CAPTURE = REPLSET_SUMMARY + '?from=$__from&to=$__to&var-cluster=${1}&var-rs_nm=${2}'
ROW_TO_INSTANCE = (INSTANCE_SUMMARY +
                   '?var-service_name=${__field.labels.service_name:percentencode}&${__url_time_range}')


def ROW_TO_REPLSET(rs_label):
    return (REPLSET_SUMMARY + '?var-cluster=${__field.labels.cluster:percentencode}'
            '&var-rs_nm=${__field.labels.' + rs_label + ':percentencode}&${__url_time_range}')


DRILLDOWN_DASHBOARDS = ['MongoDB_Backup_Details', 'MongoDB_Cluster_Summary',
                        'MongoDB_ReplSet_Summary', 'MongoDB_Router_Summary']

# Grids and timelines whose cells or rows are PMM service names.
SERVICE_GRIDS = [('MongoDB_ReplSet_Summary', 1674), ('MongoDB_Router_Summary', 1178)]
SERVICE_TIMELINES = [('MongoDB_Router_Summary', 1174)]


def load(name):
    with open(os.path.join(MONGO_DIR, name + '.json')) as f:
        return json.load(f)


def panel(dash, panel_id):
    """The panel with this id, at the top level or inside a row."""
    for p in dash['panels']:
        for candidate in [p, *p.get('panels', [])]:
            if candidate.get('id') == panel_id:
                return candidate
    raise KeyError(f'no panel {panel_id} in {dash["title"]}')


def walk(node):
    """Every dict in a dashboard, depth first."""
    if isinstance(node, dict):
        yield node
        for v in node.values():
            yield from walk(v)
    elif isinstance(node, list):
        for v in node:
            yield from walk(v)


def js_regex(pattern):
    """Grafana's stringToJsRegex: /body/flags is a regex, anything else an exact match."""
    m = re.fullmatch(r'/(.*?)/(g?i?m?y?s?)', pattern)
    if not m:
        return re.compile('^' + pattern + '$')
    flags = re.IGNORECASE if 'i' in m.group(2) else 0
    return re.compile(m.group(1), flags)


def polystat_resolve(p, cell_name):
    """(display name, link) of a polystat cell, as grafana-polystat-panel 2.1.16 builds them."""
    options = p['options']
    display = cell_name
    if options.get('globalRegexPattern'):
        m = js_regex(options['globalRegexPattern']).search(cell_name)
        if m and m.groups():
            display = ' '.join(g for g in m.groups() if g)
    for override in options['overrideConfig']['overrides']:
        m = js_regex(override['metricName']).search(cell_name)
        if override['enabled'] and m:
            url = override['clickThrough']
            for i, value in enumerate([m.group(0), *m.groups()]):
                value = 'undefined' if value is None else value
                url = url.replace('${%d}' % i, value, 1).replace('$%d' % i, value, 1)
            return display, url
    url = options['globalClickthrough'].replace('${__cell_name}', quote(cell_name, safe="-_.!~*'()"))
    return display, url


def all_uids():
    uids = set()
    for path in glob.glob(os.path.join(DASH_DIR, '**', '*.json'), recursive=True):
        with open(path) as f:
            uid = json.load(f).get('uid')
        if uid:
            uids.add(uid)
    return uids


class TestServiceGrids(unittest.TestCase):
    def test_service_grids_link_to_instance_summary(self):
        for name, panel_id in SERVICE_GRIDS:
            with self.subTest(dashboard=name, panel=panel_id):
                p = panel(load(name), panel_id)
                options = p['options']
                self.assertEqual(options['globalClickthrough'], GRID_TO_INSTANCE)
                self.assertTrue(options['globalClickthroughNewTabEnabled'])
                self.assertTrue(options['globalClickthroughSanitizedEnabled'])
                self.assertEqual(polystat_resolve(p, 'rs101')[1],
                                 GRID_TO_INSTANCE.replace('${__cell_name}', 'rs101'))

    def test_service_timelines_link_to_instance_summary(self):
        for name, panel_id in SERVICE_TIMELINES:
            with self.subTest(dashboard=name, panel=panel_id):
                p = panel(load(name), panel_id)
                self.assertEqual(p['fieldConfig']['defaults'].get('links'),
                                 [{'title': 'MongoDB Instance Summary', 'url': ROW_TO_INSTANCE,
                                   'targetBlank': True}])
                for target in p['targets']:
                    self.assertRegex(target['expr'], r'by ?\(service_name\)')


class TestLinkTargets(unittest.TestCase):
    def test_link_targets_exist(self):
        uids = all_uids()
        for name in DRILLDOWN_DASHBOARDS:
            urls = []
            for d in walk(load(name)):
                urls += [d[k] for k in ('url', 'clickThrough', 'globalClickthrough')
                         if isinstance(d.get(k), str)]
            for uid in re.findall(r'/graph/d/([^/?]+)', ' '.join(urls)):
                with self.subTest(dashboard=name, uid=uid):
                    self.assertIn(uid, uids)


if __name__ == '__main__':
    unittest.main()
