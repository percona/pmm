#!/usr/bin/env python3
"""Checks that every PT Summary panel declares the ID variable it reads.

Run from the repo root:  python3 -m unittest discover -s dashboards/misc -p 'test_*.py' -v
"""

import json
import os
import re
import unittest

REPO = os.environ.get('PMM_REPO', os.getcwd())
DASH_DIR = os.path.join(REPO, 'dashboards', 'dashboards')


def panels(items):
    for panel in items:
        yield panel
        yield from panels(panel.get('panels', []))


class PTSummaryPanelTest(unittest.TestCase):

    def test_targets_reference_their_variable(self):
        # The datasource builds "$<variableName>" itself, so Grafana sees no
        # variable in the query unless another field of the target names it.
        checked = 0
        missing = []
        for dp, dns, fns in os.walk(DASH_DIR):
            dns.sort()
            for fn in sorted(f for f in fns if f.endswith('.json')):
                path = os.path.join(dp, fn)
                where = os.path.relpath(path, REPO)
                with self.subTest(path=path), open(path, encoding='utf-8') as fh:
                    dashboard = json.load(fh)
                    variables = {v.get('name') for v in dashboard.get('templating', {}).get('list', [])}
                    for panel in panels(dashboard.get('panels', [])):
                        if panel.get('type') != 'pmm-pt-summary-panel':
                            continue
                        for target in panel.get('targets', []):
                            query_type = target.get('queryType') or {}
                            name = query_type.get('variableName') or 'node_id'
                            rest = json.dumps({k: v for k, v in target.items() if k != 'queryType'})
                            ref = re.compile(r'\$%s\b|\$\{%s\b|\[\[%s\b' % ((re.escape(name),) * 3))
                            checked += 1
                            if name not in variables:
                                missing.append(f'{where}: panel "{panel.get("title")}" reads "${name}", '
                                               'which the dashboard does not define')
                            elif not ref.search(rest):
                                missing.append(f'{where}: panel "{panel.get("title")}" needs "${name}" '
                                               'in a target field outside queryType')
        self.assertGreater(checked, 0, f'no PT Summary panels found under {DASH_DIR}')
        self.assertEqual(missing, [])


if __name__ == '__main__':
    unittest.main(verbosity=2)
