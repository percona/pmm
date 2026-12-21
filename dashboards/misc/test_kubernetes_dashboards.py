"""Contract for the provisioned Kubernetes dashboards (PMM-13674).

These checks pin what an edit must keep: uids and links, the cluster label contract,
and the OpenShift/PS query fixes.
"""
import glob
import json
import os
import re
import subprocess
import unittest
from urllib.parse import quote

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), '..', '..'))
DASH_DIR = os.path.join(REPO, 'dashboards', 'dashboards')
K8S_DIR = os.path.join(DASH_DIR, 'Kubernetes')
CLEANUP = os.path.join(REPO, 'dashboards', 'misc', 'cleanup-dash.py')
DS = {'type': 'prometheus', 'uid': 'PA58DA793C7250F1B'}
EXPECTED = {
    'Kubernetes_Overview.json': ('k8s-overview', 'Kubernetes Overview'),
    'Kubernetes_Clusters.json': ('k8s-clusters', 'Kubernetes Clusters'),
    'Database_Clusters_on_Kubernetes.json': ('k8s-db-clusters', 'Database Clusters on Kubernetes'),
    'Kubernetes_Cluster_Summary.json': ('k8s-cluster-summary', 'Kubernetes Cluster Summary'),
    'Database_Cluster_on_Kubernetes.json': ('k8s-db-cluster', 'Database Cluster on Kubernetes'),
    'Kubernetes_Pod.json': ('k8s-pod', 'Kubernetes Pod'),
    'Kubernetes_Node.json': ('k8s-node', 'Kubernetes Node'),
}


def load(name):
    with open(os.path.join(K8S_DIR, name)) as f:
        return json.load(f)


def walk(node):
    """Every dict in a dashboard, depth first."""
    if isinstance(node, dict):
        yield node
        for v in node.values():
            yield from walk(v)
    elif isinstance(node, list):
        for v in node:
            yield from walk(v)


def organize(panel):
    return next(t for t in panel['transformations'] if t['id'] == 'organize')['options']


def exprs(dash):
    return [d['expr'] for d in walk(dash) if isinstance(d.get('expr'), str)]


def group_end(s, start):
    """Index of the parenthesis that closes the one at s[start]."""
    depth = 0
    for i in range(start, len(s)):
        depth += {'(': 1, ')': -1}.get(s[i], 0)
        if depth == 0:
            return i
    raise ValueError('unbalanced parentheses')


def all_uids():
    uids = set()
    for path in glob.glob(os.path.join(DASH_DIR, '**', '*.json'), recursive=True):
        with open(path) as f:
            uid = json.load(f).get('uid')
        if uid:
            uids.add(uid)
    return uids


class KubernetesDashboardsTest(unittest.TestCase):
    def test_files_uids_and_titles(self):
        self.assertEqual(sorted(os.listdir(K8S_DIR)), sorted(EXPECTED))
        for name, (uid, title) in EXPECTED.items():
            d = load(name)
            self.assertEqual((d['uid'], d['title']), (uid, title), name)
            self.assertEqual(d['tags'], ['Kubernetes', 'Percona'], name)

    def test_cleanup_check_passes(self):
        for name in EXPECTED:
            r = subprocess.run(['python3', CLEANUP, '--check-only', os.path.join(K8S_DIR, name)],
                               capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, name + '\n' + r.stdout)

    def test_no_dev_uids_left(self):
        for name in EXPECTED:
            with open(os.path.join(K8S_DIR, name)) as f:
                self.assertNotIn('k8s-v2', f.read(), name)

    def test_datasource_is_the_object_form(self):
        for name in EXPECTED:
            for d in walk(load(name)):
                if 'datasource' in d:
                    self.assertEqual(d['datasource'], DS, name)

    def test_cluster_variables_match_only_labelled_clusters(self):
        # ".*" also matches series with no k8s_cluster_id (a phantom cluster). Other "All"
        # variables (the Pod page's repeated container) keep Grafana's value list.
        for name in EXPECTED:
            for v in load(name)['templating']['list']:
                if v['name'] == 'k8s_cluster' and v.get('includeAll'):
                    self.assertEqual(v.get('allValue'), '.+', name)

    def test_root_filesystem_accepts_rhcos(self):
        for name in EXPECTED:
            for e in exprs(load(name)):
                self.assertNotIn('mountpoint="/"', e, name)

    def test_percona_server_metric_name(self):
        for name in EXPECTED:
            for e in exprs(load(name)):
                self.assertNotIn('kube_ps_status_state', e, name)
                self.assertNotIn('|ps)_status_state', e, name)

    def test_overview_joins_keep_the_cluster(self):
        # The Overview spans several clusters; node and namespace names repeat across them.
        for e in exprs(load('Kubernetes_Overview.json')):
            for keys in re.findall(r'\bon \(([^)]*)\)', e):
                keys = [k.strip() for k in keys.split(',') if k.strip()]
                if keys and keys != ['service_name']:
                    self.assertIn('k8s_cluster_id', keys, e)

    def test_link_targets_exist(self):
        uids = all_uids()
        for name in EXPECTED:
            text = json.dumps(load(name))
            static = set(re.findall(r'/graph/d/([A-Za-z0-9_-]+)', text))
            generated = set(re.findall(r'\\"(?:goto|pmm_dash|pmm_cdash)\\", \\"([A-Za-z0-9_-]+)\\"', text))
            for uid in static | generated:
                self.assertIn(uid, uids, f'{name} links to {uid}')

    def test_empty_view_panel_stays_empty_in_links(self):
        # ${__data.fields.x} interpolates the shown text, so a noValue placeholder in an empty cell becomes viewPanel=<placeholder>.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') != 'table':
                    continue
                for field in set(re.findall(r'viewPanel=\$\{__data\.fields\.(\w+)\}', json.dumps(p['fieldConfig']))):
                    no_value = p['fieldConfig']['defaults'].get('noValue')
                    for o in p['fieldConfig']['overrides']:
                        m = o['matcher']
                        if (m['id'] == 'byName' and m['options'] == field) or (m['id'] == 'byRegexp' and re.search(m['options'], field)):
                            no_value = next((pr['value'] for pr in o['properties'] if pr['id'] == 'noValue'), no_value)
                    self.assertEqual(no_value, '', f"{name}: {p['title']} {field}")

    def test_oom_kills_come_from_the_last_termination(self):
        # cAdvisor's container_oom_events_total stays 0 when memory.oom.group makes the kernel kill the whole container.
        for name in EXPECTED:
            self.assertFalse('container_oom_events_total' in json.dumps(load(name)), name)
        oom = [e for e in exprs(load('Kubernetes_Overview.json')) if 'reason="OOMKilled"' in e]
        self.assertTrue(oom)
        for e in oom:
            self.assertIn('kube_pod_container_status_restarts_total', e)
            self.assertIn('and on (k8s_cluster_id, namespace, pod, container) (kube_pod_container_status_last_terminated_reason', e)

    def test_backups_failed_counts_jobs_that_gave_up(self):
        # A Job retries in new pods, so failed pods count attempts and stay after a retry succeeds.
        failed_pods = 'phase="Failed"} == 1) and on (k8s_cluster_id, namespace, pod) kube_pod_owner{owner_kind="Job"}'
        backups = [e for e in exprs(load('Kubernetes_Overview.json')) if failed_pods in e]
        self.assertEqual(len(backups), 2)
        for e in backups:
            n = e.count(failed_pods)
            self.assertEqual(e.count('topk by (k8s_cluster_id, namespace, owner_name) (1,'), n)
            self.assertEqual(e.count('kube_job_failed{k8s_cluster_id=~"$k8s_cluster",condition="true"} == 1'), n)

    def test_overview_counts_local_path_volumes_by_their_node_disk(self):
        # A local-path PVC reports the node disk it lives on, so that disk filling up is the volume filling up.
        ov = load('Kubernetes_Overview.json')
        shared = 'on (k8s_cluster_id, namespace, persistentvolumeclaim) (abs('
        tile = next(t['expr'] for t in walk(ov) if t.get('legendFormat') == 'Volumes > 85%')
        self.assertIn('kubelet_volume_stats_used_bytes', tile)
        self.assertFalse(shared in tile, 'Volumes > 85% leaves out local-path volumes')
        rows = next(t['expr'] for p in walk(ov) if p.get('title') == 'Needs attention' for t in p['targets'])
        self.assertEqual((rows.count(' unless ' + shared), rows.count(' and ' + shared)), (1, 1))
        self.assertIn('"detail", "local-path: shares the disk of $1", "node", "(.+)"', rows)

    def test_node_scatter_maps_raw_fields(self):
        # The XY chart migrates options of panels older than 11.1, and partitioning by cluster keeps only the raw field names.
        d = load('Kubernetes_Clusters.json')
        p = next(p for p in d['panels'] if p['type'] == 'xychart')
        self.assertGreaterEqual(float(p['pluginVersion'].rsplit('.', 1)[0]), 11.1)
        s = p['options']['series'][0]
        self.assertEqual([s[k]['matcher']['options'] for k in ('x', 'y', 'size')], ['Value #A', 'Value #B', 'Value #C'])
        self.assertEqual(p['transformations'][-1], {'id': 'partitionByValues', 'options': {'fields': ['k8s_cluster_id'], 'keepFields': True}})
        self.assertTrue(all(t['expr'].endswith('$nodes)') or t['expr'].endswith(' $nodes') for t in p['targets']))
        self.assertIn('nodes', [v['name'] for v in d['templating']['list']])
        self.assertIn('var-node=${__data.fields.node}&', json.dumps(p['fieldConfig']['overrides']))

    def test_overview_explains_an_empty_pmm(self):
        # An empty table shows only its header, so the docs pointer is in the description.
        panels = {p['title']: p for p in load('Kubernetes_Clusters.json')['panels']}
        self.assertIn('PMM documentation', panels['Kubernetes clusters']['description'])

    def test_cluster_without_databases_counts_zero(self):
        panels = {p['title']: p for p in load('Kubernetes_Clusters.json')['panels']}
        props = [o['properties'] for o in panels['Kubernetes clusters']['fieldConfig']['overrides'] if o['matcher']['options'] == 'DB clusters']
        self.assertIn({'id': 'noValue', 'value': '0'}, props[0])

    def test_no_problem_state_is_not_red(self):
        # "✓ None" is the tile's no-value text; it takes the base threshold colour, so the base must not be the alarm colour.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') == 'stat' and p.get('fieldConfig', {}).get('defaults', {}).get('noValue') == '✓ None':
                    steps = p['fieldConfig']['defaults']['thresholds']['steps']
                    self.assertNotEqual(steps[0]['color'], '#d03b3b', f"{name}: {p['title']}")
                    self.assertIn({'color': '#d03b3b', 'value': 1}, steps, f"{name}: {p['title']}")

    def _summary_rows(self):
        panels = sorted(load('Kubernetes_Overview.json')['panels'], key=lambda p: (p['gridPos']['y'], p['gridPos']['x']))
        return panels[0], panels[1]

    def test_overview_summary_rows(self):
        # Inventory is one Canvas (one-line "label value" tiles); problems are one stat panel. Each row's hover menu
        # sits over its last tile, so that tile's value is moved clear of it.
        inventory, problems = self._summary_rows()
        self.assertEqual((inventory['type'], problems['type']), ('canvas', 'stat'))
        self.assertEqual((len(inventory['targets']), len(problems['targets'])), (7, 5))
        self.assertTrue(inventory['transparent'])
        self.assertEqual(inventory['options']['tooltip']['mode'], 'none', 'no data pop-up over the numbers')
        els = inventory['options']['root']['elements']
        tiles = [e for e in els if e['type'] == 'rectangle' and not e.get('links')]
        self.assertEqual(min(e['placement']['right'] for e in tiles), 0)
        last = [e for e in els if e['type'] == 'text' and e['name'].endswith(str(len(tiles) - 1))]
        self.assertGreaterEqual(min(e['placement']['right'] for e in last), 3, 'last value kept clear of the panel menu')
        # Canvas clicks only on an element's own oneClick link (field links are ignored): one layer on top of each tile.
        clicks = [e for e in els if e.get('links')]
        self.assertEqual(els[-len(tiles):], clicks, 'every tile has a click layer, drawn last')
        # Each tile opens the list its number counts.
        want = [('k8s-clusters', 'Kubernetes clusters'), ('k8s-clusters', 'Kubernetes clusters'), ('k8s-db-clusters', 'Database clusters'),
                ('k8s-db-clusters', 'Database pods')]
        dashes = {load(n)['uid']: load(n) for n in EXPECTED}
        for e, (uid, title) in zip(clicks, want):
            (l,) = e['links']
            self.assertTrue(l['oneClick'], e['name'])
            pid = next(p['id'] for p in walk(dashes[uid]) if p.get('type') == 'table' and p.get('title') == title)
            self.assertTrue(l['url'].startswith(f'/graph/d/{uid}?viewPanel=panel-{pid}&'), f"{e['name']}: {l['url']}")
        self.assertEqual((problems['title'], problems['description'], problems['options']['orientation']), ('', '', 'vertical'))
        ovs = problems['fieldConfig']['overrides']
        self.assertEqual([o['matcher']['options'] for o in ovs], [t['legendFormat'] for t in problems['targets']])
        for o in ovs:
            self.assertTrue(o['properties'][0]['value'][0]['title'].endswith('Click to see which.'), o['matcher']['options'])
        self.assertTrue(dict((q['id'], q['value']) for q in ovs[-1]['properties'])['unit'].startswith('suffix:\u00a0'))

    def test_overview_totals_render_as_slash(self):
        inventory, _ = self._summary_rows()
        units = {o['matcher']['options']: o['properties'][0]['value'] for o in inventory['fieldConfig']['overrides'] if o['properties'][0]['id'] == 'unit'}
        self.assertEqual(sorted(units.values()), ['prefix:/'] * 3)

    def test_overview_problem_tiles_quiet_when_zero(self):
        for problems in (p for p in load('Kubernetes_Overview.json')['panels'] if p['type'] == 'stat'):
            d = problems['fieldConfig']['defaults']
            self.assertNotEqual(d['thresholds']['steps'][0]['color'], '#7a2230')
            self.assertIn({'color': '#7a2230', 'value': 1}, d['thresholds']['steps'])
            self.assertEqual(d['mappings'][0]['options']['0']['text'], '✓')
            for t in problems['targets']:
                # The zero still links to the tile's list, or the link would be /graph/d/?var-….
                self.assertRegex(t['expr'], r'or on \(\) label_replace\(label_replace\(.*vector\(0\).*\), "goto", "[\w-]+", "", ""\), "view", "[\w-]*", "", ""\)$',
                                 t['legendFormat'])

    def test_overview_problem_tiles_stay_one_per_problem(self):
        # A series per cluster turns each tile into one tile per cluster, too narrow for its name.
        for problems in (p for p in load('Kubernetes_Overview.json')['panels'] if p['type'] == 'stat'):
            for t in problems['targets']:
                e = t['expr']
                self.assertIn('"k8s_cluster_id", "$$__all", "", ""', e, t['legendFormat'])
                for m in re.finditer(r'label_replace\(label_replace\((?:sum|count) by \(k8s_cluster_id\) \(', e):
                    per_cluster = e[m.start() + len('label_replace(label_replace('):group_end(e, m.end() - 1) + 1]
                    self.assertIn(f'and on () (count({per_cluster}) == 1)', e, t['legendFormat'])

    def test_problem_tiles_count_things_not_events(self):
        # A tile counts the rows its click lists; a sum of events grows with the time range and matches no list.
        for problems in (p for p in load('Kubernetes_Overview.json')['panels'] if p['type'] == 'stat'):
            for t in problems['targets']:
                self.assertIn(' * 0 + 1), "goto", "', t['expr'], t['legendFormat'])
                self.assertNotIn('sum(sum by (k8s_cluster_id)', t['expr'], t['legendFormat'])

    def test_attention_filter_follows_the_tiles(self):
        ov = load('Kubernetes_Overview.json')
        options = {o['text']: o['value'] for o in next(v for v in ov['templating']['list'] if v['name'] == 'problem')['options']}
        self.assertEqual(next(iter(options.items())), ('All', '.*'))
        q = next(p for p in ov['panels'] if p.get('title') == 'Needs attention')['targets'][0]['expr']
        self.assertTrue(q.startswith('label_replace(label_match(label_join(('), q[:80])
        self.assertIn('"_f", ": ", "kind", "problem"), "_f", "$problem"), "detail", "—", "detail", "") or on () label_replace(vector(1), "problem", "✓ Nothing', q)
        rows = {f'{k}: {p}' for k, p in re.findall(r'"kind", "([^"]+)", "", ""\), "problem", "([^"]+)", "", ""\)', q)}
        for text, value in options.items():
            self.assertTrue(any(re.fullmatch(value, r) for r in rows), text)
        # Each restart row says how often its pod restarted, since the tiles count pods.
        self.assertEqual(q.count('count_values by (k8s_cluster_id, namespace, pod) ("restarts", '), 2)
        for problems in (p for p in ov['panels'] if p['type'] == 'stat'):
            for o in problems['fieldConfig']['overrides']:
                name, url = o['matcher']['options'], o['properties'][0]['value'][0]['url']
                if name != 'Clusters not ready':
                    self.assertIn(f'&var-problem={quote(options[name], safe="")}&', url, name)
            for t in problems['targets']:
                # Opening the list in panel view keeps the unfiltered rows: the remount drops the re-query.
                self.assertNotIn('"goto", "k8s-overview", "", ""), "view", "panel-4"', t['expr'], t['legendFormat'])

    def test_db_cluster_health_reads_the_pod_map_twice(self):
        # Every read of the pod map joins all pods, so the Overview took seconds when each health check read it nine times.
        head = '(6 - max by (k8s_cluster_id, namespace, db_cluster) '
        found = 0
        for name in EXPECTED:
            for e in exprs(load(name)):
                self.assertNotIn('> 0 < 1) * 0 + 5', e, name)
                for m in re.finditer(re.escape(head), e):
                    ready = e[m.end():group_end(e, m.end()) + 1]
                    self.assertTrue(e[m.end() + len(ready):].startswith(f' - 4 * min by (k8s_cluster_id, namespace, db_cluster) {ready})'), name)
                    self.assertIn('kube_pod_info{', ready, name)
                    found += 1
        self.assertGreater(found, 0)
        tile = next(t['expr'] for t in walk(load('Kubernetes_Overview.json')) if t.get('legendFormat') == 'Clusters not ready')
        self.assertEqual(tile.count(head), 3)

    def test_overview_is_tiles_and_one_attention_list(self):
        # The Overview lists only what needs attention, so it stays short at scale; full lists are separate dashboards.
        panels = sorted(load('Kubernetes_Overview.json')['panels'], key=lambda p: (p['gridPos']['y'], p['gridPos']['x']))
        self.assertEqual([p['type'] for p in panels], ['canvas', 'stat', 'stat', 'table'])
        tiles = [t['legendFormat'] for p in panels[1:3] for t in p['targets']]
        self.assertEqual(len(tiles), 10)
        for new in ('Backups failed', 'Operators down', 'Pods pending'):
            self.assertIn(new, tiles)
        attn = panels[3]
        self.assertEqual(attn['title'], 'Needs attention')
        # one query, so an empty result is still one row ("✓ Nothing needs attention"), never a bare grid
        self.assertEqual(len(attn['targets']), 1)
        q = attn['targets'][0]['expr']
        self.assertIn('✓ Nothing needs attention', q)
        # "restarts > 0 * on(...)" binds as "restarts > (0 * ...)", so the comparison is parenthesized.
        self.assertRegex(q, r'\(\(\(sum by \(k8s_cluster_id, namespace, pod\) \(round\(increase_prometheus\(kube_pod_container_status_restarts_total[^)]*\)\)\) > 0\) and on [^*]*\)\) \* on \(k8s_cluster_id, namespace, pod\) group_left \(terminated\)')
        # an operator that restarts for a few seconds is not "down"
        self.assertIn('max_over_time(kube_deployment_status_replicas_available', q)
        # restarts look back over the range: a pod deleted since then does not need attention
        self.assertIn('> 0) and on (k8s_cluster_id, namespace, pod) max by (k8s_cluster_id, namespace, pod) (kube_pod_info', q)

    def test_database_clusters_list_filters(self):
        d = load('Database_Clusters_on_Kubernetes.json')
        vars_ = {v['name']: v for v in d['templating']['list']}
        for name in ('k8s_cluster', 'namespace'):
            self.assertTrue(vars_[name]['multi'], name)
        self.assertEqual([p['title'] for p in d['panels']], ['Database clusters', 'Database pods'])

    def test_database_pods_leave_out_job_pods(self):
        # Backup Job pods are not database pods: a finished one is never Ready.
        for name in ('Kubernetes_Overview.json', 'Kubernetes_Cluster_Summary.json', 'Database_Clusters_on_Kubernetes.json'):
            for e in exprs(load(name)):
                if 'kube_pod_container_info' in e:
                    self.assertIn('owner_kind="Job"', e, name)

    def test_pmm_status_covers_haproxy(self):
        # PMM monitors operator HAProxy pods through an external exporter; they have no <engine>_up metric.
        for name in EXPECTED:
            for e in exprs(load(name)):
                if 'mysql_up' in e:
                    self.assertIn('external-exporter', e, name)

    def test_tile_labels_have_room(self):
        # Canvas text does not shrink, so a label must get enough of the tile width to stay on one line.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') != 'canvas':
                    continue
                els = {e['name']: e['placement'] for e in p['options']['root']['elements']}
                for n, tile in els.items():
                    if n.startswith('tile'):
                        lab = els['label' + n[4:]]
                        w = 100 - tile['left'] - tile['right']
                        self.assertGreaterEqual(100 - lab['left'] - lab['right'], 0.8 * w - 0.6 - 0.01, f'{name} {n}')

    def test_db_cluster_header_is_one_tile_row(self):
        d = load('Database_Cluster_on_Kubernetes.json')
        row = min(d['panels'], key=lambda p: (p['gridPos']['y'], p['gridPos']['x']))
        self.assertEqual(row['type'], 'canvas')
        self.assertEqual([t['legendFormat'] for t in row['targets']], ['Engine', 'State', 'Pods ready', 'Pods ready · total', 'Restarts'])
        els = {e['name']: e for e in row['options']['root']['elements']}
        # Engine shows its name (a label turned into a column) and opens that engine's PMM dashboards.
        self.assertEqual(els['value0']['config']['text']['field'], 'engine')
        self.assertIn({'id': 'labelsToFields', 'options': {'mode': 'columns', 'keepLabels': ['engine', 'pmm_curl']},
                       'filter': {'id': 'byRefId', 'options': 'A'}}, row['transformations'])
        self.assertEqual(els['click0']['links'][0]['url'], '${__data.fields.pmm_curl:raw}')
        pods = next(p['id'] for p in walk(d) if p.get('type') == 'table' and p.get('title') == 'Pods')
        for i in (2, 3):
            self.assertIn(f'viewPanel=panel-{pods}&', els[f'click{i}']['links'][0]['url'], i)
        # State and Restarts are status tiles: the tile colour follows the value.
        for i, label in ((1, 'State'), (3, 'Restarts')):
            self.assertEqual(els[f'tile{i}']['background']['color']['field'], label)

    def test_headers_are_one_tile_row(self):
        # Each dashboard opens with one Canvas row of one-line tiles; a linked tile opens the list behind its number.
        here = lambda title: ('', title)
        want = {
            'Kubernetes_Cluster_Summary.json': [('Nodes ready', here('Nodes')), ('Pods running', here('Pods')),
                                                ('DB clusters ready', here('Database clusters')), ('CPU limits', here('Namespaces')),
                                                ('Memory limits', here('Namespaces')), ('Namespaces', here('Namespaces'))],
            'Kubernetes_Pod.json': [('Phase', here('Containers')), ('Ready', here('Containers')), ('Restarts', here('Containers')), ('Age', None),
                                    ('Node', ('k8s-node', None)), ('DB cluster', ('${__data.fields.dbgoto}', None)), ('In PMM', ('${__data.fields.pmm_dash}', None))],
            'Kubernetes_Node.json': [('Status', None), ('Kubelet', None), ('OS', None), ('CPU requested', here('Pods on this node')),
                                     ('Memory requested', here('Pods on this node')), ('Pods / max', here('Pods on this node'))],
        }
        for name, tiles in want.items():
            d = load(name)
            row = min(d['panels'], key=lambda p: (p['gridPos']['y'], p['gridPos']['x']))
            self.assertEqual((row['type'], row['gridPos']['h']), ('canvas', 2), name)
            els = {e['name']: e for e in row['options']['root']['elements']}
            self.assertEqual([els[f'label{i}']['config']['text']['fixed'] for i in range(len(tiles))], [t[0] for t in tiles], name)
            for i, (label, target) in enumerate(tiles):
                click = els.get(f'click{i}')
                if target is None:
                    self.assertIsNone(click, f'{name} {label}')
                    continue
                uid, table = target
                url = click['links'][0]['url']
                self.assertTrue(url.startswith(f"/graph/d/{uid or d['uid']}?"), f'{name} {label}: {url}')
                if table:
                    pid = next(p['id'] for p in walk(d) if p.get('type') == 'table' and p.get('title') == table)
                    self.assertIn(f'viewPanel=panel-{pid}&', url, f'{name} {label}')
                    for v in [t['name'] for t in d['templating']['list']]:
                        self.assertIn(f'${{{v}:queryparam}}', url, f'{name} {label} keeps ${v}')

    def test_data_links_see_every_query(self):
        # A Canvas link reads ${__data.fields.x} from the first frame only: rows whose links use data concatenate all frames.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') == 'canvas' and '${__data.fields.' in json.dumps(p['options']):
                    self.assertEqual(p['transformations'][-1], {'id': 'concatenate', 'options': {'frameNameMode': 'drop'}}, name)

    def test_percent_of_limit_is_per_container(self):
        # Each container is divided by its own limit, then the busiest is taken: summing usage over only the
        # limited containers' limits overstates the pod.
        lim = [e for e in exprs(load('Database_Cluster_on_Kubernetes.json'))
               if 'kube_pod_container_resource_limits' in e and ('container_cpu_usage_seconds_total' in e or 'container_memory_working_set_bytes' in e)]
        self.assertGreaterEqual(len(lim), 4)
        for e in lim:
            self.assertIn('sum by (k8s_cluster_id, namespace, pod, container) (kube_pod_container_resource_limits', e)

    def test_limits_look_like_limits(self):
        # Limit lines are red; % of limit warns at 80% and alarms at 100%.
        for p in load('Kubernetes_Pod.json')['panels']:
            for o in p.get('fieldConfig', {}).get('overrides', []):
                if o['matcher']['options'] == 'Limit':
                    self.assertEqual(next(x['value'] for x in o['properties'] if x['id'] == 'color')['fixedColor'], '#d03b3b', p['title'])
        d = load('Database_Cluster_on_Kubernetes.json')
        pct = [p for p in d['panels'] if '% of limit' in p['title']]
        self.assertEqual(len(pct), 2)
        for p in pct:
            self.assertEqual([s['value'] for s in p['fieldConfig']['defaults']['thresholds']['steps']], [None, 0.8, 1], p['title'])

    def test_db_cluster_shows_components_without_limits(self):
        # Proxies, config servers and orchestrators often have no limit, so they never appear in "% of limit" charts.
        titles = [p['title'] for p in load('Database_Cluster_on_Kubernetes.json')['panels']]
        self.assertIn('CPU used, per pod', titles)
        self.assertIn('Memory used, per pod', titles)

    def test_storage_shows_free_bytes(self):
        # A percentage hides the size: every PVC table and fullest-disk tile also shows free bytes.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') == 'table' and 'PVC' in json.dumps(p.get('transformations', [])):
                    cols = organize(p)['renameByName'].values()
                    self.assertIn('Free', cols, f"{name}: {p['title']}")
        row = self._storage_row()
        legends = [t['legendFormat'] for t in row['targets']]
        for tile in ('Fullest volume', 'Fullest node disk'):
            self.assertIn(f'{tile} · extra', legends)
            unit = next(o for o in row['fieldConfig']['overrides'] if o['matcher']['options'] == f'{tile} · extra')['properties']
            self.assertIn({'id': 'unit', 'value': 'suffix: GiB free'}, unit, tile)

    def _storage_row(self):
        cs = load('Kubernetes_Cluster_Summary.json')
        storage = next(p for p in cs['panels'] if p['type'] == 'row' and p['title'] == 'Storage')['gridPos']['y']
        return next(p for p in cs['panels'] if p['type'] == 'canvas' and p['gridPos']['y'] == storage + 1)

    def test_storage_row_is_one_tile_row(self):
        # Same one-line tiles as the headers, each opening the list behind it.
        row = self._storage_row()
        els = {e['name']: e for e in row['options']['root']['elements']}
        want = [('PVCs bound', 'Persistent volume claims'), ('Requested', 'Persistent volume claims'),
                ('Fullest volume', 'Persistent volume claims'), ('Fullest node disk', 'Nodes'), ('PVCs not bound', 'Persistent volume claims')]
        self.assertEqual([els[f'label{i}']['config']['text']['fixed'] for i in range(len(want))], [w[0] for w in want])
        self.assertIn('PVCs bound · total', [t['legendFormat'] for t in row['targets']])
        ids = {p['title']: p['id'] for p in load('Kubernetes_Cluster_Summary.json')['panels'] if p['type'] == 'table'}
        for i, (_, table) in enumerate(want):
            self.assertIn(f'viewPanel=panel-{ids[table]}&', els[f'click{i}']['links'][0]['url'], table)
        # no data must not leave Canvas's "Double click to set text" placeholder
        for t in row['targets']:
            if t['legendFormat'].startswith('Fullest'):
                self.assertTrue(t['expr'].endswith('or on () vector(-1)'), t['legendFormat'])

    def test_pod_tables_say_why_containers_restarted(self):
        # Every pod list that counts restarts also shows the last termination reason, one row per pod.
        for name, title in (('Database_Cluster_on_Kubernetes.json', 'Pods'), ('Database_Clusters_on_Kubernetes.json', 'Database pods'),
                            ('Kubernetes_Cluster_Summary.json', 'Pods that need attention'), ('Kubernetes_Pod.json', 'Containers')):
            p = next(p for p in walk(load(name)) if p.get('type') == 'table' and p.get('title') == title)
            self.assertIn('Last termination', organize(p)['renameByName'].values(), f'{name}: {title}')
            if title != 'Containers':
                self.assertIn('topk by (k8s_cluster_id, namespace, pod) (1,', json.dumps(p['targets']), f'{name}: {title} one row per pod')

    def test_state_bars_bridge_short_gaps(self):
        # A kube-state-metrics restart leaves ~1 min without samples: bridge gaps up to 10 min, show longer ones.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') == 'state-timeline':
                    self.assertEqual(p['fieldConfig']['defaults']['custom'].get('spanNulls'), 600000, f"{name}: {p['title']}")

    def test_every_panel_says_why_it_is_empty(self):
        # Every data panel says why it is empty instead of "No data".
        for name in EXPECTED:
            for p in load(name)['panels']:
                if p['type'] in ('row', 'canvas'):
                    continue
                self.assertTrue(p['fieldConfig']['defaults'].get('noValue'), f"{name}: {p.get('title') or p['type']}")

    def test_lists_filter_and_link(self):
        # Lists filter from their headers, and every number opens its list.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') == 'table':
                    self.assertTrue(p['fieldConfig']['defaults']['custom']['filterable'], f"{name}: {p['title']}")
        cs = load('Kubernetes_Cluster_Summary.json')
        ns = next(v for v in cs['templating']['list'] if v['name'] == 'namespace')
        self.assertEqual((ns['multi'], ns['includeAll'], ns['allValue']), (True, True, '.+'))
        pods = next(p for p in walk(cs) if p.get('type') == 'table' and p.get('title') == 'Pods')
        self.assertTrue(pods['options']['footer']['enablePagination'])
        self.assertTrue(all('namespace=~"$namespace"' in t['expr'] for t in pods['targets']))
        ids = {p['title']: p['id'] for p in walk(cs) if p.get('type') == 'table'}
        cl = next(p for p in load('Kubernetes_Clusters.json')['panels'] if p.get('title') == 'Kubernetes clusters')
        links = {o['matcher']['options']: o['properties'] for o in cl['fieldConfig']['overrides']}
        for col, table in (('Nodes', 'Nodes'), ('Ready', 'Nodes'), ('DB clusters', 'Database clusters'),
                           ('Pods running', 'Pods'), ('Restarts', 'Pods that need attention')):
            url = next(p['value'][0]['url'] for p in links[col] if p['id'] == 'links')
            self.assertTrue(url.startswith(f"/graph/d/k8s-cluster-summary?viewPanel=panel-{ids[table]}&var-k8s_cluster=${{__data.fields.k8s_cluster_id}}"), f'{col}: {url}')

    def test_node_numbers_explain_themselves(self):
        # Panels whose numbers need a definition ("allocatable", "pods / max") explain them.
        for name in ('Kubernetes_Cluster_Summary.json', 'Kubernetes_Node.json'):
            for p in load(name)['panels']:
                if 'allocatable' in p.get('title', ''):
                    self.assertIn('kubelet', p['description'], f"{name}: {p['title']}")
        for p in load('Kubernetes_Node.json')['panels']:
            if p.get('title', '').startswith('Disk '):
                self.assertIn('one line per device', p['description'].lower(), p['title'])

    def test_pods_list_shows_only_existing_pods(self):
        # Restarts look back over the whole time range: only pods that still exist are listed.
        pods = next(p for p in walk(load('Kubernetes_Cluster_Summary.json')) if p.get('type') == 'table' and p.get('title') == 'Pods')
        for t in pods['targets']:
            if 'restarts_total' in t['expr'] or 'last_terminated_reason' in t['expr']:
                self.assertIn('and on (k8s_cluster_id, namespace, pod) max by (k8s_cluster_id, namespace, pod) (kube_pod_info', t['expr'], t['refId'])

    def test_detects_databases_from_any_operator(self):
        # A database pod runs a database image (any operator, Helm chart or StatefulSet); its cluster is the
        # app.kubernetes.io/instance label, else the owning controller.
        for name in EXPECTED:
            for e in exprs(load(name)):
                self.assertNotIn('percona-.+-operator', e, name)
        inv = self._summary_rows()[0]
        pods = next(t['expr'] for t in inv['targets'] if t['legendFormat'] == 'Database pods ready · total')
        for marker in ('kube_pod_container_info', 'mongo', 'postgres', 'mysql', 'valkey', 'operator',
                       'label_app_kubernetes_io_instance', 'owner_name'):
            self.assertIn(marker, pods)

    def test_cluster_state_without_an_operator_state(self):
        # Clusters without a Percona custom resource get their state from pod readiness: Ready, Degraded, Down.
        d = load('Database_Clusters_on_Kubernetes.json')
        t = next(p for p in d['panels'] if p['title'] == 'Database clusters')
        state = next(x['expr'] for x in t['targets'] if x['refId'] == 'B')
        self.assertIn('kube_(psmdb|pxc|pg|ps_mysql)_status_state', state)
        self.assertIn('kube_pod_status_ready', state)
        maps = next(o for o in t['fieldConfig']['overrides'] if o['matcher']['options'] == 'State')['properties'][0]['value'][0]['options']
        self.assertEqual((maps['5']['text'], maps['6']['text']), ('◐ Degraded', '✕ Down'))
        dbc = load('Database_Cluster_on_Kubernetes.json')
        stt = next(p for p in dbc['panels'] if p['type'] == 'state-timeline')
        self.assertIn('6', stt['fieldConfig']['defaults']['mappings'][0]['options'])
        vars_ = {v['name']: v for v in dbc['templating']['list']}
        for v in ('namespace', 'db_cluster'):
            self.assertIn('query_result(', vars_[v]['definition'], v)

    def test_tiles_never_show_the_canvas_placeholder(self):
        # A missing field makes Canvas print "Double click to set text": every tile query falls back to -1 (or "—"),
        # and every shown field maps -1 to "—" (blank for totals and extras).
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') != 'canvas':
                    continue
                maps = {o['matcher']['options']: json.dumps(o['properties']) for o in p['fieldConfig']['overrides']}
                for t in p['targets']:
                    where = f"{name}: {t['legendFormat']}"
                    self.assertRegex(t['expr'], r'or on \(\) (vector\(-1\)|label_replace\(vector\(-?\d\), "[a-z_]+", "[^"]*", "", ""\))$', where)
                    if not t['legendFormat'].endswith(' · link'):
                        self.assertIn('"-1"', maps.get(t['legendFormat'], ''), where)

    def test_one_line_per_object_gets_its_own_colour(self):
        # A chart with one series per pod, container, PVC or disk uses the palette, so each series has its own colour.
        for name in EXPECTED:
            for p in load(name)['panels']:
                if p['type'] != 'timeseries' or not re.search(r'\{\{(pod|container|persistentvolumeclaim|device)\}\}', json.dumps(p['targets'])):
                    continue
                self.assertEqual(p['fieldConfig']['defaults']['color']['mode'], 'palette-classic', f"{name}: {p['title']}")
                self.assertFalse([o for o in p['fieldConfig']['overrides'] if o['matcher']['id'] == 'byFrameRefID'], f"{name}: {p['title']}")
        legends = {p['title']: [t['legendFormat'] for t in p['targets']] for p in load('Database_Cluster_on_Kubernetes.json')['panels']}
        for title in ('Network — received (+) / sent (−), per pod', 'Disk I/O, per pod'):
            self.assertTrue(all('{{component}}' in l for l in legends[title]), title)

    def test_queries_have_no_stray_escapes(self):
        # A backslash before a quote is a generator escaping bug, never valid PromQL here.
        for name in EXPECTED:
            for e in exprs(load(name)):
                self.assertNotIn('\\"', e, name)

    def test_pmm_link_follows_the_service_type(self):
        # An HAProxy or ProxySQL pod of a MySQL cluster opens its own PMM dashboard, not MySQL Instance Summary.
        for name, title, ref in (('Database_Cluster_on_Kubernetes.json', 'Pods', 'J'), ('Database_Clusters_on_Kubernetes.json', 'Database pods', 'F')):
            p = next(p for p in walk(load(name)) if p.get('type') == 'table' and p.get('title') == title)
            e = next(t['expr'] for t in p['targets'] if t['refId'] == ref)
            self.assertIn('group_left (pmm_url) max by (service_name, pmm_url) (label_join(label_replace(', e, name)
            self.assertIn('"pmm_url", "/graph/d/$1-instance-summary?var-service_name=", "service_type", "(.+)"), '
                          '"pmm_url", "", "pmm_url", "service_name")', e, name)
        h = next(t['expr'] for t in load('Kubernetes_Pod.json')['panels'][0]['targets'] if t['refId'] == 'H')
        self.assertTrue(h.startswith('max by (pmm_dash) (label_replace(') and '"pmm_dash", "$1-instance-summary", "service_type", "(.+)")' in h)

    def test_a_pod_not_in_pmm_has_no_pmm_link(self):
        # The table drops a link whose URL is empty, so the whole URL is one field that is empty for a pod PMM does not monitor.
        for name, title in (('Database_Cluster_on_Kubernetes.json', 'Pods'), ('Database_Clusters_on_Kubernetes.json', 'Database pods')):
            p = next(p for p in walk(load(name)) if p.get('type') == 'table' and p.get('title') == title)
            links = [l for o in p['fieldConfig']['overrides'] for prop in o['properties'] if prop['id'] == 'links' for l in prop['value']]
            pmm = [l for l in links if 'in PMM' in l['title']]
            self.assertTrue(pmm, name)
            self.assertEqual({l['url'] for l in pmm}, {'${__data.fields.pmm_url:raw}'}, name)
            o = next(o for o in p['fieldConfig']['overrides'] if o['matcher'] == {'id': 'byName', 'options': 'pmm_url'})
            self.assertIn({'id': 'noValue', 'value': ''}, o['properties'], name)

    def test_a_cluster_not_in_pmm_has_no_pmm_link(self):
        # Only a cluster with a pod that is a PMM service gets the pmm_curl label, so an empty URL drops the link.
        clusters = next(p for p in load('Database_Clusters_on_Kubernetes.json')['panels'] if p.get('title') == 'Database clusters')
        header = next(p for p in walk(load('Database_Cluster_on_Kubernetes.json')) if p.get('id') == 1)
        for name, p in (('Database clusters', clusters), ('Database Cluster header', header)):
            a = next(t['expr'] for t in p['targets'] if t['refId'] == 'A')
            self.assertIn('max by (k8s_cluster_id, namespace, db_cluster, engine, pmm_curl) (label_join(label_replace(', a, name)
            self.assertIn('and on (k8s_cluster_id, namespace, db_cluster) count by (k8s_cluster_id, namespace, db_cluster) (', a, name)
            self.assertIn('"pmm_curl", "/graph/d/$1?var-cluster=", "pmm_cdash", "(.+)"), "pmm_curl", "", "pmm_curl", "db_cluster") '
                          'or on (k8s_cluster_id, namespace, db_cluster) (max by', a, name)
            urls = {l['url'] for l in walk(p) if 'in PMM' in l.get('title', '') and 'url' in l}
            self.assertEqual(urls, {'${__data.fields.pmm_curl:raw}'}, name)
        o = next(o for o in clusters['fieldConfig']['overrides'] if o['matcher'] == {'id': 'byName', 'options': 'pmm_curl'})
        self.assertIn({'id': 'noValue', 'value': ''}, o['properties'])

    def test_pending_pods_were_created_five_minutes_ago(self):
        # A pod Pending for seconds has one sample in the 5m window, and min_over_time of one sample is that sample.
        es = [e for e in exprs(load('Kubernetes_Overview.json')) if 'phase="Pending"}[5m]' in e]
        self.assertEqual(len(es), 2)
        for e in es:
            self.assertEqual(e.count('phase="Pending"}[5m]) == 1 and on (k8s_cluster_id, namespace, pod) time() - kube_pod_created{'),
                             e.count('phase="Pending"}[5m]'))
            self.assertIn('} > 300)', e)

    def test_ha_restarts_survive_a_cluster_rename(self):
        # A k8sClusterId change starts a second series for the same container: counting each one counts a restart twice.
        with open(os.path.join(DASH_DIR, 'PMM Health', 'PMM_HA_Health_Overview.json')) as f:
            d = json.load(f)
        exprs_ = [t['expr'] for p in walk(d) for t in p.get('targets', []) if 'restarts_total' in t.get('expr', '')]
        self.assertEqual(len(exprs_), 3)
        for e in exprs_:
            self.assertIn('increase_prometheus((max by (exported_pod, container) (kube_pod_container_status_restarts_total{', e)
            self.assertIn('}))[$__range:1m])', e)
            self.assertNotIn('increase(kube_pod_container_status_restarts_total', e)

    def test_pod_finds_the_cluster_of_a_sidecar_pod(self):
        # The engine of a pod's cluster comes from its database pods, not from the pod shown, which may be HAProxy or PgBouncer.
        for t in load('Kubernetes_Pod.json')['panels'][0]['targets']:
            e = t['expr']
            for m in re.finditer(r'group_left \(db_type, pmm_dash\) topk by \(k8s_cluster_id, namespace, db_cluster\) \(1, ', e):
                self.assertNotIn('pod="$pod"', e[m.end():group_end(e, m.end() - 4)], t['legendFormat'])

    def test_a_pod_outside_a_database_cluster_has_no_cluster_link(self):
        # ${__data.fields.db_cluster} interpolates the "—" placeholder, which opened an empty Database Cluster.
        p = next(p for p in walk(load('Kubernetes_Node.json')) if p.get('type') == 'table' and p.get('title') == 'Pods on this node')
        o = next(o for o in p['fieldConfig']['overrides'] if o['matcher'] == {'id': 'byName', 'options': 'Database cluster'})
        self.assertIn({'id': 'noValue', 'value': ''}, o['properties'])
        f = next(t['expr'] for t in load('Kubernetes_Pod.json')['panels'][0]['targets'] if t['refId'] == 'F')
        self.assertIn('"dbgoto", "k8s-db-cluster", "", "")', f)
        self.assertIn('"db_cluster", "—", "", ""), "dbgoto", "k8s-db-clusters", "", "")', f)

    def test_node_scatter_size_has_a_range(self):
        # The XY chart sizes a point by (v - min) / (max - min): one value is NaN and draws nothing. A zero without CPU
        # or memory is never drawn and keeps the range open.
        p = next(p for p in load('Kubernetes_Clusters.json')['panels'] if p['type'] == 'xychart')
        c = next(t['expr'] for t in p['targets'] if t['refId'] == 'C')
        self.assertTrue(c.startswith('max by (k8s_cluster_id) ('), c[:60])
        self.assertIn(') * 0 or (count by (k8s_cluster_id, node) (', c)

    def test_attention_links_set_only_their_own_variable(self):
        p = next(p for p in load('Kubernetes_Overview.json')['panels'] if p.get('title') == 'Needs attention')
        url = json.dumps(p['fieldConfig']['overrides'])
        self.assertIn('&var-namespace=${__data.fields.lns}&var-${__data.fields.lvar}=${__data.fields.name}&', url)
        self.assertNotIn('var-pod=${__data.fields.name}', url)
        e = p['targets'][0]['expr']
        for goto, var in (('k8s-db-cluster', 'db_cluster'), ('k8s-pod', 'pod'), ('k8s-node', 'node')):
            self.assertIn(f'"lvar", "{var}", "goto", "{goto}")', e)

    def test_empty_tables_show_their_no_value_text(self):
        # A table shows noValue only when no frame has a field; empty instant queries still bring Time and Value #X.
        # Group by drops a frame without its label fields, so a table with no rows has no fields.
        for name in EXPECTED:
            for p in walk(load(name)):
                if p.get('type') != 'table' or len(p.get('targets', [])) < 2:
                    continue
                where = f"{name}: {p['title']}"
                self.assertEqual([t['id'] for t in p['transformations']], ['merge', 'groupBy', 'organize'], where)
                fields = p['transformations'][1]['options']['fields']
                for f in organize(p)['includeByName']:
                    raw = f.removesuffix(' (lastNotNull)')
                    want = {'aggregations': ['lastNotNull'], 'operation': 'aggregate'} if raw.startswith('Value #') else {'aggregations': [], 'operation': 'groupby'}
                    self.assertEqual(fields[raw], want, f'{where} {f}')
                    self.assertEqual(f == raw, not raw.startswith('Value #'), f'{where} {f}')

    def test_cluster_selector_lists_only_clusters_reporting_in_the_range(self):
        # label_values() reads VictoriaMetrics' per-day index: a cluster that stopped reporting stayed listed all day.
        for name in EXPECTED:
            v = next(v for v in load(name)['templating']['list'] if v['name'] == 'k8s_cluster')
            q = 'query_result(max by (k8s_cluster_id) (last_over_time(kube_node_info[$__range])))'
            self.assertEqual((v['definition'], v['query']['query'], v['query']['qryType'], v['regex'], v['refresh']),
                             (q, q, 5, '/k8s_cluster_id="([^"]+)"/', 2), name)

    def test_a_cluster_scaled_to_zero_shows_down(self):
        # With no pod left, a cluster without an operator is found by its PVCs, whose StatefulSet has 0 replicas.
        head = '(max by (k8s_cluster_id, namespace, pod, db_cluster, db_type, pmm_dash) ((label_replace('
        on = ' or on (k8s_cluster_id, namespace, db_cluster) '
        for name in EXPECTED:
            for e in exprs(load(name)) + [v['query']['query'] for v in load(name)['templating']['list'] if isinstance(v.get('query'), dict)]:
                if head not in e:
                    continue
                for key, tail in (('(6 - max by (k8s_cluster_id, namespace, db_cluster) (', on + '(max by (k8s_cluster_id, namespace, db_cluster) (max by (k8s_cluster_id, namespace, db_cluster, db_type) (label_replace('),
                                  ('max by (k8s_cluster_id, namespace, db_cluster, db_type) (' + head, on + 'max by (k8s_cluster_id, namespace, db_cluster, db_type) (label_replace('),
                                  ('query_result(count by (db_cluster) (' + head, on + 'max by (k8s_cluster_id, namespace, db_cluster, db_type) (label_replace(')):
                    for m in re.finditer(re.escape(key), e):
                        start = m.start() if key.startswith('(6') else m.end() - len(head)
                        self.assertTrue(e[group_end(e, start) + 1:].startswith(tail), f'{name}: {key[:40]}')
                for stopped in re.findall(r'max by \(k8s_cluster_id, namespace, db_cluster, db_type\) \(label_replace\(label_replace\(kube_persistentvolumeclaim_labels.*?== 0\)\)\)', e):
                    for engine in ('MongoDB', 'PostgreSQL', 'MySQL', 'Valkey'):
                        self.assertIn(f'"db_type", "{engine}"', stopped, name)
                    for prefix in ('[^-]+-', '[^-]+-[^-]+-', '[^-]+-[^-]+-[^-]+-'):
                        self.assertIn(f'"persistentvolumeclaim", "{prefix}(.+)-[0-9]+"', stopped, name)
                    self.assertIn('and on (k8s_cluster_id, namespace, statefulset) (kube_statefulset_replicas{', stopped, name)

    def test_experimental_folder_is_gone(self):
        self.assertFalse(os.path.exists(os.path.join(DASH_DIR, 'Kubernetes (experimental)')))


if __name__ == '__main__':
    unittest.main()
