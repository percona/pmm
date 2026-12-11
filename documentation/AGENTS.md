# PMM Documentation Development Guidelines

> **Parent guide**: [AGENTS.md](../AGENTS.md) — product overview, architecture, domain model, global conventions
> **Related**: [api/AGENTS.md](../api/AGENTS.md) (protobuf behind the API reference)

This file covers where the docs live, how they publish and how release-note entries work. The writing rules (voice, page structure, Markdown conventions, admonitions, icons, word choices and page templates) are in the `pmm-doc` skill of the `pmm-dev` plugin in [percona/pmm-ai](https://github.com/percona/pmm-ai/tree/main/plugins/pmm-dev/skills/pmm-doc), with the steps to cover a change. Use it whenever a change affects what users see, and whenever you write or edit a page under `documentation/docs/`.

Every rule below was checked against the published pages under `docs/` rather than carried over on faith. Where a rule deliberately departs from what is published today, it says so and tells you not to sweep the old pages.

## Scope

| Path | What it is | Who writes it |
|------|-----------|---------------|
| `documentation/docs/` | User documentation, MkDocs Material | The developer shipping the change; `@percona/pmm-docs` approves via CODEOWNERS |
| `documentation/docs/release-notes/` | One page per released version | Entries go to `next.md` on `main`; the RC job turns it into `X.Y.Z.md` |
| `documentation/api/` | Public API reference, synced to a separate product by `.github/workflows/api-docs.yml` | Update when endpoints change; not governed by the style rules below |
| `documentation/mkdocs-base.yml` | Site config **and the `nav:` tree** | Anyone adding or moving a page |
| `documentation/variables.yml` | `{{release}}`, `{{version}}`, `{{release_date}}` macros | Nobody: the publish job sets them from the `vX.Y.Z` tag; the committed values only show in local previews |
| `dev/docs/` | Developer process docs | Not user documentation — different audience, no rules here |

Dashboard panel `description` strings and PMM UI strings are in-product copy, not documentation. They live in `dashboards/` and `ui/` and are covered by those guides.

## Publishing

**The site is published from the release branch of the latest GA version, not from `main`.** `.github/workflows/documentation.yml` publishes from `pmm-<latest GA>` on each push there that touches `documentation/**`, and when its `v<latest GA>` tag is created. Documentation merged to `main` goes live with the release that ships it; the edit button on the site opens the file on that release branch.

To fix a live page, merge the fix to `main` with the `doc-hotfix` label (added before or after the merge). `.github/workflows/doc-hotfix.yml` copies the PR's `documentation/` changes to `pmm-<latest GA>`, which republishes the site, and comments on the PR with the result; on a conflict, open a PR against that branch by hand. A documentation commit made directly on the release branch must reach `main` with `git cherry-pick -x <sha>`: the `Documentation fixes reached main` job fails, on each release-branch push and every weekday, until every such commit since GA is on `main`.

The release branch is cut at RC, before GA. Pushes to it do not publish until its `v<version>` tag exists, so a fix during RC goes there like any code fix: merge it to `main` with the `rc-hotfix` label (added before or after the merge). `.github/workflows/rc-hotfix.yml` cherry-picks it to the newest `pmm-X.Y.Z` that has no `vX.Y.Z` tag yet and comments on the PR with the result; on a conflict, the comment gives the `git cherry-pick -x` command to open a PR against that branch by hand. It never carries `next.md`.

Before it builds, the publish job sets `release`, `version` and `release_date` in `variables.yml` from the `v<version>` tag, and dates every undated release notes entry in the `mkdocs-base.yml` menu from its own tag. Do not edit them for a release. It does not build the PDF, so `output_path` and `cover_subtitle` in `mkdocs-pdf.yml`, and the `**Release date**` line of `X.Y.Z.md`, are still set in the release notes PR.

CI on a documentation PR:

| Check | What it does | Blocking |
|-------|--------------|----------|
| `linkspector` (`.github/workflows/linkspector.yml`) | Resolves every link under `documentation/docs/`, config in `documentation/.linkspector.yml` | Yes — `fail_level: error` |
| `make doc-check-images` (inside `documentation.yml`) | Lists images under `docs/images/` that neither a page nor the root `README.md` references | No — reports only; still clean up after yourself with `make doc-remove-images` |

## Layout

```
documentation/
├── docs/                    # one directory per chapter
│   ├── install-pmm/         # reworked chapter — use as the style benchmark
│   ├── quickstart/ use/ admin/ configure-pmm/ backup/ alert/ advisors/
│   ├── reference/           # dashboards, glossary, FAQ, third-party components
│   ├── release-notes/       # one file per version, newest linked from index.md
│   ├── troubleshoot/ pmm-upgrade/ uninstall-pmm/ discover-pmm/
│   └── images/ assets/ css/ js/ fonts/
├── api/                     # public API reference (separate publishing pipeline)
│   └── images/              # images used only by the root README.md
├── mkdocs-base.yml          # site config + nav; mkdocs.yml and mkdocs-pdf.yml INHERIT it
├── variables.yml            # release variables
├── WRITERS-NOTES.md         # admonition colours, icons, symbols
└── CONTRIBUTING.md          # contributor workflow
```

Pages carry **no YAML front matter** — not one does. Start the file with its `# H1` and nothing else.

## Writing rules

Use the `pmm-doc` skill. Before you open the PR, check every default, limit, version, and UI or menu name you state against the code or Helm chart it describes, and update every page that describes a changed behavior.

To add a page, add its `nav:` entry in `mkdocs-base.yml` (not `mkdocs.yml`), link to it from the pages a reader arrives from, and preview with `make doc-build-preview`.

## Release notes

Every user-facing change gets one release-note entry on the page for the version it ships in. Write it in the form it will publish in:

```markdown
### ✅ Fixed issues

- [PMM-15310](https://perconadev.atlassian.net/browse/PMM-15310): Fixed an issue where PMM Client could get stuck showing as **Disconnected** after a network interruption, with metrics and Query Analytics data no longer flowing. The connection now recovers automatically within about a minute.
```

Rules for the entry:

- It goes under one of the `## 📝 Changelog` headings: `### 📈 Improvements` (Feature and Improvement tickets), `### ✅ Fixed issues` (Bug tickets) or `### 🔶 Known issues` (a defect you are shipping knowingly). The emoji are part of the heading, so match the scaffolded template exactly, and don't add headings: at RC the writer groups fixes by area and moves security fixes to the `## 🔒 Security` section.
- Every entry is a single bullet opening with the linked ticket key: `- [PMM-XXXXX](https://perconadev.atlassian.net/browse/PMM-XXXXX): `. A known issue says what the reader sees and what to do about it.
- Write what the user saw and what changes for them, not how the code changed. Leave out internal IDs, component internals, package names and chart axes. Write "Query Analytics could miss queries or show changing totals", not "PMM now creates the database with one ID on every replica".
- Start every fixed issue with "Fixed an issue where" and the symptom the user saw, then say what works now.
- Keep each entry to one or two sentences, about 45 words. Put lists of panels, columns or checks on the doc page, and link to it.
- Give each user-visible change its own entry. A fix goes under Fixed issues even when it shares a ticket with an improvement.
- If users have to do something before or after upgrading, say it in the entry with a link: "Before you upgrade, [remove the spaces](…)", "If you turned off one of these checks, turn off its replacement". Also add it as a bullet under `## ⚠️ Breaking changes`, and a planned removal to `### 🗓️ Plan ahead`.
- If the change could be a release highlight, such as a new page, workflow or major option, attach a screenshot of the result to the PR, or a video of up to 30 seconds if it's a flow. The writer picks the highlights and their visuals at RC.
- Link the action, not the page title: "To get started, [find your hot shards](…)", not "For details, see [Page title](…)". Links are relative from `release-notes/` (`../reference/nomad.md`).
- Changed or removed API endpoints and fields go in `documentation/api/release-notes/X.Y.Z.md`, with what to update in scripts. The product release note gets one sentence and a link to it.

Put the entry in `documentation/docs/release-notes/next.md` on `main`: it holds the next release, whatever its number, and is never published. A fix for a version in RC goes in that version's `X.Y.Z.md` instead, and its `rc-hotfix` cherry-pick to `pmm-X.Y.Z` carries the entry. An entry left in `next.md` does not reach the release branch: the PR comment asks to move it to `X.Y.Z.md` in another `rc-hotfix` PR.

Right before the RC job (`pmm3-release-candidate` in Jenkins) creates `pmm-X.Y.Z`, it turns `next.md` into `X.Y.Z.md` on `main`, lists it in the index and nav, and starts `next.md` over from `documentation/resources/release-notes-template.md`. It does nothing when `X.Y.Z.md` already exists. The version comes from `VERSION` in [Percona-Lab/pmm-submodules](https://github.com/Percona-Lab/pmm-submodules/blob/main/VERSION). The doc team writes the intro, highlights, security fixes, breaking changes and release date in `X.Y.Z.md`, following the `pmm-rn-create` skill of the `pmm-dev` plugin in percona/pmm-ai, on `main` and cherry-picked to `pmm-X.Y.Z`. An entry whose code is reverted on the release branch, as features are on a patch, comes out of `X.Y.Z.md` on both and goes back to `next.md`.

At GA the site build fails unless `X.Y.Z.md` is the same on `pmm-X.Y.Z` and on `main`, and `next.md` on `pmm-X.Y.Z` is still empty: an entry there came with a cherry-picked fix and belongs in `X.Y.Z.md`.

## Build and preview

```shell
# Live reload at http://127.0.0.1:8000/ (Docker; builds the pmm-doc-build image on first run)
make doc-build-preview

# One-off build, as CI runs it
make doc-build

# List images no page or README.md references (ACTION=remove to delete them)
make doc-check-images

# PDF — Percona staff only; bump the version in mkdocs-base.yml first
make doc-build-pdf
```

## Key Files to Reference

- `documentation/mkdocs-base.yml` — site config, markdown extensions, plugins, and the `nav:` tree
- `documentation/variables.yml` — `{{release}}`, `{{version}}`, `{{release_date}}`
- `documentation/docs/install-pmm/` — the reworked chapter; the closest thing to a house-style reference
- `documentation/docs/release-notes/3.9.1.md` — a release notes page in its published shape
- `documentation/.linkspector.yml` — link checker config, including the ignore list
- `.github/workflows/documentation.yml` — the publish job
- `documentation/Makefile` — `doc-build`, `doc-build-preview`, `doc-check-images`
