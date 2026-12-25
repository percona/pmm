# Nightly reports (GitHub Pages)

The Jenkins nightly orchestrator (`pmm/v3/pmm3-nightly-orchestrator.groovy` in
Percona-Lab/jenkins-pipelines) publishes one report per build at the end of its
`Report` stage, to the `gh-pages` branch under `nightly/`:

- `nightly/index.html` — copied from `pages/nightly/pages/index.html` on every publish.
- `nightly/data/index.json` — every report, oldest first; rebuilt on each publish.
- `nightly/reports/<run_id>.json` — one report per build (`run_id` is `jenkins-<build number>`).

`pages/nightly/ci/build_report.sh <results.json>` turns the orchestrator's `results` map into
a report. A lane that is a GitHub Actions run (`github nightly-test-suite`) is expanded
into that run's jobs. Every job carries its `source` (`jenkins` or `github`) and one of
these groups, which is the unit the page summarises and one Investigate button covers:

| Group | Source | Lanes / jobs |
|-------|--------|--------------|
| Package AMD | GitHub | `Package Tests` amd64 cells and its `prepare` and `summary` jobs |
| Package ARM | GitHub | `Package Tests` arm64 cells |
| Upgrade | GitHub | `PMM Upgrade` |
| Upgrade AMI | Jenkins | `upgrade / ami <version>` |
| Nightly | Jenkins | `nightly / docker`, `docker arm64`, `ami`, `helm`, `ha` |
| Nightly Compatibility | Jenkins | `compat / client <version>` |
| UI | Jenkins | `ui / <tag>` |
| HA, OpenShift & GSSAPI | Jenkins | `ha`, `ha backup-restore`, `ha upgrade`, `openshift`, `nightly / gssapi` |
| E2E Tests | GitHub | `E2E Tests Matrix` |
| CLI Integration | GitHub | `CLI integration` |
| CLI Integration Compatibility | GitHub | `Compatibility CLI (<version>)` |
| Integrations | GitHub | `GSSAPI Tests Matrix`, `pmm3-helm`, `PMM_PSMDB_PBM_FULL`, `PMM_PROXYSQL`, `PMM_PDPGSQL` |

A lane or job no rule matches lands in `Other`; add a rule in `build_report.sh`
(and the page's `GROUP_ORDER`) when the orchestrator gains a lane.
`pages/nightly/ci/publish_report.sh <report.json>` pushes it.

The page lists the builds; Details opens one build, one section per group and one row
per job. A group with failures gets one Investigate in Claude button whose prompt
covers all of that group's failed jobs.

## Claims and findings

Two scripts write to a report; both go through `publish_report.sh`, which merges into
the existing report instead of replacing it.

```sh
# Before investigating a group: others see "Being investigated by <login>" on it
# for 12 hours, and the Investigate in Claude button asks before a second session starts.
pages/nightly/ci/claim.sh jenkins-123 "CLI Integration Compatibility" <login>

# One finding per root cause, listing every group it explains. Drops that author's claim.
pages/nightly/ci/finding.sh jenkins-123 <login> "test bug" "one-line summary" \
  https://github.com/percona/pmm-qa/pull/1511 "CLI Integration Compatibility" "E2E Tests"
```

`verdict` is one of `test bug`, `setup bug`, `product bug`, or `unstable` only when none of
those fits (external cause, passed on re-run). The link (or `-` for none; required for
`unstable` and `setup bug`) is the green re-run, fix PR or Jira bug; the page labels it
`Re-run`, `PR #N` or `PMM-N`. A group whose findings are all `unstable` or `setup bug` shows
its failed jobs as unstable.
Claims are per group: claiming one group never touches another group's claim.
Findings only ever append.

The Investigate in Claude button opens a session that claims the group, runs the
investigator from percona/pmm-ai (`plugins/pmm-qa/agents/investigator.md`) as a
subagent, and publishes what it returns with `finding.sh`. The investigator itself
knows nothing about this report.

In CI, set `PAGES_REMOTE` (or `GITHUB_TOKEN` and `GITHUB_REPOSITORY`) so the push is
authenticated; in a session the git credentials of the checkout are used.

## Tests page and quarantine

Every Playwright job in the GitHub suites uploads a `test-results-*` artifact
(`pages/nightly/ci/compact_results.js` over Playwright's JSON report). With `GH_TOKEN` set,
`build_report.sh` adds those results to the report as `tests`; `publish_report.sh` keeps
them in `nightly/tests/<run_id>.json` for the last 30 runs (`HISTORY_RUNS`) and builds
`nightly/data/tests.json`, which the Tests page (`pages/tests/index.html`, served at
`tests/`) reads. A test is keyed by its `id` annotation, else its PMM-T key, else file and
title; its `area` and `story` annotations show on the page.

`e2e/quarantine.json` lists skipped tests: `{"test", "until", "reason", "by"}`. The
`quarantine` auto fixtures of both suites (e2e and cli) skip a listed test through `until`;
it runs again the day after.
The page's Quarantine button copies a new entry and opens the file in GitHub's editor. The
change is a pull request, so a skip starts only once a pmm-qa code owner merges it.
The page groups tests by folder and spec file, job, tag or area; each group opens on its own.

The Nightly page's "Release candidates" filter (`#rc`) lists the builds whose image tag
ends in `-rc`, as the QA evidence for a release.

## Site layout

`pages/index.html` is the site landing page; the nightly publisher writes it, `pages/site.css`,
`pages/tests/` and `pages/migration/` to the `gh-pages` root. Every page links `site.css` for
the palette, font and top bar: add a tab there and in each page's `<nav class="tabs">`. The performance dashboard lives under
`performance/`, published by `pages/performance/ci/publish_report.sh`.
