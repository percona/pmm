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
GRID_TO_REPLSET_BY_CAPTURE = (REPLSET_SUMMARY + '?from=$__from&to=$__to&var-cluster=${1}&var-rs_nm=${2}'
                              '&${environment:queryparam}')
ROW_TO_INSTANCE = (INSTANCE_SUMMARY +
                   '?var-service_name=${__field.labels.service_name:percentencode}&${__url_time_range}')


def ROW_TO_REPLSET(rs_label):
    return (REPLSET_SUMMARY + '?var-cluster=${__field.labels.cluster:percentencode}'
            '&var-rs_nm=${__field.labels.' + rs_label + ':percentencode}&${__url_time_range}'
            '&${environment:queryparam}')


DRILLDOWN_DASHBOARDS = ['MongoDB_Backup_Details', 'MongoDB_Cluster_Summary',
                        'MongoDB_ReplSet_Summary', 'MongoDB_Router_Summary']

# Grids and timelines whose cells or rows are PMM service names.
SERVICE_GRIDS = [('MongoDB_ReplSet_Summary', 1674), ('MongoDB_Router_Summary', 1178)]
SERVICE_TIMELINES = [('MongoDB_Router_Summary', 1174)]

# Grids and timelines whose members are joined to their own exporter's service_name: query A holds the
# members PMM matched to a service, query B the rest. Each entry names the member label and the replica set label.
ENCODED_GRIDS = [
    ('MongoDB_Backup_Details', 12, 'host', 'replica_set'),
    ('MongoDB_Cluster_Summary', 1310, 'member_idx', 'rs_nm'),
    ('MongoDB_Cluster_Summary', 1306, 'member_idx', 'rs_nm'),
]
SPLIT_TIMELINES = [
    ('MongoDB_Backup_Details', 2, 'host', 'replica_set'),
    ('MongoDB_Cluster_Summary', 1281, 'member_idx', 'rs_nm'),
    ('MongoDB_ReplSet_Summary', 1587, 'member_idx', 'rs_nm'),
]

# Labels that identify one member in the status side, the lookup and the join, by member label.
JOIN_KEYS = {
    'host': 'environment, cluster, host, replica_set',
    'member_idx': 'environment, cluster, rs_nm, member_idx',
}

# Table columns, by their display name after the panel's organize transformation, that hold server names.
NAME_COLUMNS = [
    ('MongoDB_Backup_Details', 14, 'Host'),
    ('MongoDB_Backup_Details', 14, 'PMM service'),
    ('MongoDB_Backup_Details', 14, 'PMM node'),
    ('MongoDB_Backup_Details', 14, 'Replica set'),
    ('MongoDB_Cluster_Summary', 1309, 'Node Name'),
    ('MongoDB_Cluster_Summary', 1289, 'Service Name'),
    ('MongoDB_Cluster_Summary', 1327, 'Node'),
    ('MongoDB_ReplSet_Summary', 1675, 'Node Name'),
    ('MongoDB_ReplSet_Summary', 1045, 'Node'),
    ('MongoDB_ReplSet_Summary', 1043, 'Node'),
    ('MongoDB_ReplSet_Summary', 1681, 'Node'),
    ('MongoDB_ReplSet_Summary', 1672, 'Node'),
]

GLOBAL_REGEX = '/^([^|]+)\\|/'
SERVICE_OVERRIDE_REGEX = '/^[^|]+\\|service\\|(.+)$/'
REPLSET_OVERRIDE_REGEX = '/^[^|]+\\|replset\\|([^|]*)\\|(.+)$/'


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


POLYSTAT_NO_DATA_COLOR = '#808080'


def threshold_color(thresholds, value, default):
    """Port of polystat's getThresholdLevelForValue, returning the colour."""
    if value is None:
        return POLYSTAT_NO_DATA_COLOR
    if not thresholds:
        return default
    state, color = -1, default
    if value >= thresholds[-1]['value']:
        state, color = thresholds[-1]['state'], thresholds[-1]['color']
    if len(thresholds) == 1:
        return color
    for upper, lower in zip(reversed(thresholds), list(reversed(thresholds))[1:]):
        if lower['value'] <= value < upper['value'] and state < lower['state']:
            state, color = lower['state'], lower['color']
    return thresholds[0]['color'] if state == -1 else color


def mapping_for(p, value):
    """The result of the first value mapping that matches value, as Grafana picks it, or None."""
    for m in p['fieldConfig']['defaults'].get('mappings') or []:
        o = m['options']
        if m['type'] == 'value':
            hit = next((r for k, r in o.items() if value is not None and float(k) == value), None)
        elif m['type'] == 'range':
            hit = o['result'] if value is not None and o['from'] <= value <= o['to'] else None
        elif m['type'] == 'special' and o['match'] == 'null':
            hit = o['result'] if value is None else None
        else:
            raise AssertionError('unhandled mapping %r' % m)
        if hit and hit.get('text'):
            return hit
    return None


def polystat_color(p, value, through_override):
    """A cell's colour for value, as polystat paints it with or without a matching override (whose thresholds are [])."""
    o = p['options']
    fill, thresholds = o['globalFillColor'], o.get('globalThresholdsConfig') or []
    mapped = mapping_for(p, value)
    if through_override:
        color = threshold_color(thresholds, value, fill)
        return (mapped.get('color') or fill) if mapped else color
    color = (mapped.get('color') or fill) if mapped else fill
    return threshold_color(thresholds, value, fill) if thresholds else color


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


def targets_by_ref(p):
    return {t['refId']: t for t in p['targets']}


def split_entries():
    for name, panel_id, key, rs in ENCODED_GRIDS + SPLIT_TIMELINES:
        yield name, panel_id, key, rs, targets_by_ref(panel(load(name), panel_id))


class TestEncodedGrids(unittest.TestCase):
    def test_encoded_grids(self):
        for name, panel_id, key, rs in ENCODED_GRIDS:
            with self.subTest(dashboard=name, panel=panel_id):
                p = panel(load(name), panel_id)
                targets = targets_by_ref(p)
                self.assertEqual(sorted(targets), ['A', 'B'])
                self.assertEqual(targets['A']['legendFormat'], '{{%s}}|service|{{service_name}}' % key)
                self.assertEqual(targets['B']['legendFormat'], '{{%s}}|replset|{{cluster}}|{{%s}}' % (key, rs))
                options = p['options']
                self.assertEqual(options['globalRegexPattern'], GLOBAL_REGEX)
                overrides = options['overrideConfig']['overrides']
                self.assertEqual([(o['order'], o['label'], o['metricName'], o['clickThrough']) for o in overrides],
                                 [(0, 'PMM service', SERVICE_OVERRIDE_REGEX, GRID_TO_INSTANCE_BY_CAPTURE),
                                  (1, 'Replica set', REPLSET_OVERRIDE_REGEX, GRID_TO_REPLSET_BY_CAPTURE)])
                for o in overrides:
                    self.assertTrue(o['enabled'])
                    self.assertTrue(o['clickThroughOpenNewTab'])
                    self.assertTrue(o['clickThroughSanitize'])
                    self.assertFalse(o['clickThroughCustomTargetEnabled'])

    def test_polystat_resolution(self):
        cases = {
            ('MongoDB_Backup_Details', 12): [
                ('rs101:27017|service|rs101', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', 'rs101')),
                ('rs101:27017|service|orders|east', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', 'orders|east')),
                ('rs101:27017|service||orders', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', '|orders')),
                ('rs101:27017|service||cl1|rs1', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', '|cl1|rs1')),
                ('rs103:27017|replset|cl1|rs1', 'rs103:27017',
                 GRID_TO_REPLSET_BY_CAPTURE.replace('${1}', 'cl1').replace('${2}', 'rs1')),
            ],
            ('MongoDB_Cluster_Summary', 1310): [
                ('rs101:27017|service|rs101', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', 'rs101')),
                ('rs101:27017|service|orders|east', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', 'orders|east')),
                ('rs101:27017|service||orders', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', '|orders')),
                ('rs101:27017|service||cl1|rs1', 'rs101:27017',
                 GRID_TO_INSTANCE_BY_CAPTURE.replace('${1}', '|cl1|rs1')),
                ('rs101:27017|replset|cl1|rs1', 'rs101:27017',
                 GRID_TO_REPLSET_BY_CAPTURE.replace('${1}', 'cl1').replace('${2}', 'rs1')),
            ],
        }
        for (name, panel_id), examples in cases.items():
            p = panel(load(name), panel_id)
            for cell_name, display, url in examples:
                with self.subTest(dashboard=name, panel=panel_id, cell=cell_name):
                    self.assertEqual(polystat_resolve(p, cell_name), (display, url))

    def test_overrides_keep_cell_colours(self):
        for name, panel_id, _, _ in ENCODED_GRIDS:
            p = panel(load(name), panel_id)
            thresholds = p['options'].get('globalThresholdsConfig') or []
            # Without global thresholds, polystat leaves a null cell's colour unset, so null is compared only with them.
            values = ([None] if thresholds else []) + [-1] + [t['value'] for t in thresholds]
            for m in p['fieldConfig']['defaults'].get('mappings') or []:
                if m['type'] == 'value':
                    values += [float(k) for k in m['options']]
                elif m['type'] == 'range':
                    values += [m['options']['from'], m['options']['to']]
            for value in values:
                with self.subTest(dashboard=name, panel=panel_id, value=value):
                    self.assertEqual(polystat_color(p, value, True), polystat_color(p, value, False))

    def test_overrides_keep_panel_formatting(self):
        for name, panel_id, _, _ in ENCODED_GRIDS:
            options = panel(load(name), panel_id)['options']
            for o in options['overrideConfig']['overrides']:
                with self.subTest(dashboard=name, panel=panel_id, override=o['label']):
                    self.assertEqual(o['operatorName'], options['globalOperator'])
                    self.assertEqual(o['unitFormat'], options['globalUnitFormat'])
                    self.assertEqual(o['decimals'], str(options['globalDecimals']))
                    self.assertEqual(o['alias'], '')
                    self.assertEqual(o['thresholds'], [])
                    self.assertEqual((o['prefix'], o['suffix']), ('', ''))


class TestSplitTimelines(unittest.TestCase):
    def test_split_timelines(self):
        for name, panel_id, key, rs in SPLIT_TIMELINES:
            with self.subTest(dashboard=name, panel=panel_id):
                p = panel(load(name), panel_id)
                targets = targets_by_ref(p)
                self.assertEqual(sorted(targets), ['A', 'B'])
                self.assertEqual({t['legendFormat'] for t in targets.values()}, {'{{%s}}' % key})
                links = {o['matcher']['options']: o['properties']
                         for o in p['fieldConfig']['overrides'] if o['matcher']['id'] == 'byFrameRefID'}
                self.assertEqual(links, {
                    'A': [{'id': 'links', 'value': [{'title': 'MongoDB Instance Summary', 'url': ROW_TO_INSTANCE,
                                                     'targetBlank': True}]}],
                    'B': [{'id': 'links', 'value': [{'title': 'MongoDB ReplSet Summary', 'url': ROW_TO_REPLSET(rs),
                                                     'targetBlank': True}]}],
                })


class TestSplitJoin(unittest.TestCase):
    """Query A joins each member to its service; query B keeps the members the join left out."""

    def test_join_partitions_one_set(self):
        for name, panel_id, key, rs, t in split_entries():
            with self.subTest(dashboard=name, panel=panel_id):
                a_members, a_lookup = t['A']['expr'].split(' + on (', 1)
                b_members, b_lookup = t['B']['expr'].split(' unless on (', 1)
                self.assertEqual(a_members, b_members)
                lookup = a_lookup.split('(0 * ', 1)[1]
                self.assertEqual(b_lookup.split(') ', 1)[1], lookup[:-1])

    def test_join_keys_scope_member(self):
        # A member address can repeat across environments, and across replica sets in one cluster.
        for name, panel_id, key, rs, t in split_entries():
            keys = JOIN_KEYS[key]
            with self.subTest(dashboard=name, panel=panel_id):
                self.assertIn(' + on (%s) group_left (service_name) (0 * ' % keys, t['A']['expr'])
                self.assertIn(' unless on (%s) ' % keys, t['B']['expr'])
                members = t['A']['expr'].split(' + on (', 1)[0]
                groupings = re.findall(r'by \(([^)]*)\)', members)
                self.assertTrue(groupings)
                for grouping in groupings:
                    self.assertTrue(grouping.startswith('environment, cluster, '), grouping)
                    self.assertIn(key, grouping)

    def test_join_lookup_carries_member_keys(self):
        for name, panel_id, key, rs, t in split_entries():
            with self.subTest(dashboard=name, panel=panel_id):
                for ref in 'AB':
                    lookup = t[ref]['expr'].split('topk by (', 1)[1]
                    self.assertRegex(lookup, r'max by \(environment, cluster, ')
                    if key == 'host':
                        self.assertIn('max by (environment, cluster, host, replica_set, service_name) (', lookup)
                    if key == 'member_idx':
                        self.assertIn('max by (environment, cluster, set, name, service_name) (', lookup)
                        self.assertIn('"rs_nm", "$1", "set", "(.+)"', lookup)

    def test_join_lookup_spans_range(self):
        for name, panel_id, key, rs, t in split_entries():
            with self.subTest(dashboard=name, panel=panel_id):
                for ref in 'AB':
                    self.assertIn('[$__range] @ end()', t[ref]['expr'])

    def test_join_lookup_prefers_latest_service(self):
        # A mongod re-registered under a new service name has both names in the range; the most recent one wins.
        for name, panel_id, key, rs, t in split_entries():
            with self.subTest(dashboard=name, panel=panel_id):
                for ref in 'AB':
                    self.assertIn('tlast_over_time(', t[ref]['expr'])
                    self.assertNotIn('max_over_time(', t[ref]['expr'])

    def test_join_lookup_scoped_to_panel_set(self):
        scopes = {
            ('MongoDB_Cluster_Summary', 1310): 'set=~"$shard"',
            ('MongoDB_Cluster_Summary', 1306): 'set!~"$shard"',
            ('MongoDB_Cluster_Summary', 1281): 'set=~"$set"',
            ('MongoDB_ReplSet_Summary', 1587): 'set=~"$rs_nm"',
        }
        for (name, panel_id), scope in scopes.items():
            t = targets_by_ref(panel(load(name), panel_id))
            with self.subTest(dashboard=name, panel=panel_id):
                for ref in 'AB':
                    selector = t[ref]['expr'].split('mongodb_mongod_replset_my_name{', 1)[1].split('}', 1)[0]
                    self.assertIn(scope, selector)

    def test_join_lookup_is_unique(self):
        for name, panel_id, key, rs, t in split_entries():
            with self.subTest(dashboard=name, panel=panel_id):
                for ref in 'AB':
                    self.assertIn('topk by (%s) (1, ' % JOIN_KEYS[key], t[ref]['expr'])


class TestNameColumns(unittest.TestCase):
    def test_name_columns_copyable(self):
        for name, panel_id, column in NAME_COLUMNS:
            with self.subTest(dashboard=name, panel=panel_id, column=column):
                p = panel(load(name), panel_id)
                [organize] = [t['options'] for t in p.get('transformations', []) if t['id'] == 'organize']
                self.assertIn(column, set(organize.get('renameByName', {}).values()) | set(organize.get('indexByName', {})))
                properties = [prop for o in p['fieldConfig']['overrides']
                              if o['matcher'] == {'id': 'byName', 'options': column} for prop in o['properties']]
                self.assertIn({'id': 'custom.inspect', 'value': True}, properties)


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
