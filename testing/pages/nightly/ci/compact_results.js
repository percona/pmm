#!/usr/bin/env node
// Turns a Playwright JSON report into the per-test records the Tests page keeps:
// node compact_results.js <results.json> <suite> > test-results.json
const fs = require('fs');

const [file, suite] = process.argv.slice(2);

if (!file || !suite) {
  console.error('usage: compact_results.js <results.json> <suite>');
  process.exit(1);
}

const report = JSON.parse(fs.readFileSync(file, 'utf8'));
const tests = [];

const walk = (s, titles) => {
  const path = s.title ? [...titles, s.title] : titles;

  (s.specs || []).forEach((spec) => {
    (spec.tests || []).forEach((t) => {
      const results = t.results || [];
      const last = results[results.length - 1] || {};
      const annotations = {};

      [...(spec.annotations || []), ...(t.annotations || [])].forEach((a) => {
        if (a.type) annotations[a.type] = a.description ?? '';
      });

      const id = annotations.id || (spec.title.match(/PMM-T\d+/) || [])[0] || `${spec.file} › ${spec.title}`;

      tests.push({
        annotations,
        duration_ms: results.reduce((sum, r) => sum + (r.duration || 0), 0),
        error: t.status === 'unexpected' ? String((last.error && last.error.message) || '').slice(0, 500) : undefined,
        file: spec.file,
        id,
        name: spec.title,
        project: t.projectName || undefined,
        retries: Math.max(results.length - 1, 0),
        status: { expected: 'passed', flaky: 'flaky', skipped: 'skipped', unexpected: 'failed' }[t.status] || t.status,
        suite,
        tags: spec.tags || [],
        title: [...path.slice(1), spec.title].join(' › '),
      });
    });
  });
  (s.suites || []).forEach((child) => walk(child, path));
};

(report.suites || []).forEach((s) => walk(s, []));
process.stdout.write(JSON.stringify({ suite, tests }));
