# CONTRIBUTING.md

Contributor guide for anyone working on this package (humans, Claude Code, Cursor, Codex, etc.). This is the single source of truth for its conventions; `CLAUDE.md` imports it.

Not to be confused with this package's `AGENTS.md`: that file is the **consumer-facing** guide shipped inside the npm package (listed in `package.json` `files`) so AI tools that install Peak UI know how to use it. When the public API, peer dependencies, theme wrapper, or usage rules change, update `AGENTS.md` too. `src/package-manifest.spec.ts` fails if it stops being published, or if the guides drift from `package.json` (README install command vs. peer dependencies, `pnpm` commands, theme option names). The fonts bullet in `AGENTS.md` documents a gap (the `@fontsource/*` dependencies are declared but never imported); delete it once the library loads its own fonts.

This package's `llms.txt` is the hand-written export index shipped next to `AGENTS.md`, in the [llms.txt](https://llmstxt.org) layout: a link list per section, one line per export with its purpose and when to prefer it over the alternative. When you add, rename, or remove an export, update its line (and its Storybook link when a story title changes). `src/llms-txt.spec.ts` fails if a public export is missing, if a Storybook or source link points nowhere, or if the file stops being published. Generating it from the exports and their JSDoc is PMM-15622.

PEAK UI (`@percona/peak-ui`) is a React + MUI v7 component library published as an npm package (themed components, design tokens, form inputs). It lives in the PMM monorepo at `ui/packages/peak-ui`: PMM's packages use it from source as a workspace package, and every PMM release publishes it to npm at the PMM version. Zero infrastructure: no DB/Docker/services needed to build, test, or run Storybook.

## Commands

Run these from this folder, or from `ui/` as `pnpm --filter @percona/peak-ui <script>`. Install with `pnpm install` from `ui/`.

- **Build:** `pnpm build:package` (Rollup → `dist/`). Named apart from turbo's `build`, which PMM's image build runs: consumers read `src`, so only packing and UI CI build the bundle.
- **Build watch:** `pnpm build:package:watch`
- **Storybook dev:** `pnpm storybook:dev` (port 6006, headless via `--no-open`)
- **Storybook build:** `pnpm storybook:build`
- **Type check:** `pnpm check-types` (app + `.storybook` tsconfigs)
- **Lint:** `pnpm lint` (oxlint over `src`, `.storybook` and `scripts`, with `ui/oxlintrc.json`)
- **Format:** `pnpm format` (oxfmt write, with `ui/.oxfmtrc.json`) · **check only:** `pnpm format:check`
- **Test:** `pnpm test` (Vitest, run once) · **watch:** `pnpm test:watch`

## Verification (MANDATORY after any code change)

Before considering the work done, run the safety gate and make it pass:

```
pnpm check-types && pnpm lint && pnpm format:check && pnpm test
```

If `format:check` fails, fix it with `pnpm format` (don't hand-edit whitespace). If `check-types`, `lint`, or `test` fail, fix the underlying issue and re-run the full chain until green. Do not report a change as complete until this passes.

### Known non-blocking warnings

Pre-existing and cosmetic — do not treat as failures:

- `pnpm build:package`: a TS5096 warning (`allowImportingTsExtensions`) and a circular-dependency note.

When a change touches an export or a prop PMM uses, also run `make ci` from `ui/`: it type-checks, tests and builds every package that consumes Peak UI.

## Chromatic

A pull request that touches this package, `ui/.nvmrc`, `ui/pnpm-lock.yaml`, `ui/pnpm-workspace.yaml` or `ui/tsconfig.base.json` gets a Peak UI Chromatic check, and Merge Gatekeeper waits for it. Neither re-runs on its own:

- Visual changes fail the check. Review and accept them in Chromatic, then re-run the failed Peak UI Chromatic job, then Merge Gatekeeper.
- A pull request from a fork waits for a maintainer to approve the `chromatic-external` environment. If that takes longer than Merge Gatekeeper's 20 minutes, re-run Merge Gatekeeper once the Chromatic job finishes.

## Changelog and breaking changes

Every PMM release publishes Peak UI with a generated `CHANGELOG.md` (`scripts/changelog.mjs`): the titles of PMM commits since the previous release that touch files that ship. A pull request that breaks the public API keeps a `BREAKING CHANGE: <what consumers must do>` line in its squash commit message, so the changelog lists it under "Breaking changes". Versions follow PMM, not semver, so a breaking change can ship in a minor or patch release, and that line is how consumers find out.

## Porting a PR from percona/peak-ui

Open pull requests in the archived `percona/peak-ui` repository move over with their commits. From the old checkout, on the PR branch, with `pmm` cloned next to it:

```sh
git format-patch origin/main..HEAD --stdout | git -C ../pmm am -3 --directory=ui/packages/peak-ui
cd ../pmm/ui && pnpm format
```

## Architecture (non-obvious bits)

- **Themes** — three variants (`base`, `pmm`, `sep`) under `src/design/themes/`. `getThemeOptions(themeName)` is **curried** — call it as `getThemeOptions(name)(mode)` (the return value is `(mode) => ThemeOptions`). PMM/SEP extend Base via `mergeThemeOptions` (`src/design/merge-theme-options.ts`).
- **ThemeContextProvider** wraps MUI's `ThemeProvider` with a light/dark toggle (`ColorModeContext`), optionally persisting mode to localStorage.
- **Components** — follow the existing folder layout for new ones: component file + `.types.ts` + `.stories.tsx` + `index.ts` barrel, with **both** named and default exports, plus a line in `llms.txt`. Every prop in a `*Props` or `*Options` type, and in every type the package exports, carries a one-line `/** … */` written in UX terms (what the option means for the user); `src/prop-descriptions.spec.ts` fails when one is missing, and the sentence ships in the built `.d.ts` and in the Storybook props table. Stories never repeat it in `argTypes.<prop>.description` (the same spec fails, and it fails too when it cannot read the props of a story's `component`); that field is only for MUI pass-through props and story-only args, and the story meta names its `component` so Storybook can read the JSDoc. Form inputs (`src/components/form/inputs/`) integrate with `react-hook-form`.

## Storybook maturity tags

Every documented story carries exactly **one** maturity status on its meta (default export) `tags`, appended to built-in tags (`autodocs`/`!dev`) — never overwriting them.

- **One source of truth:** `.storybook/maturity-tags.ts` defines the closed set (`stable`, `experimental`, `needs-review`, `deprecated`), labels, descriptions, colors, and `badgeStyle`. To add or restyle a status, edit this file only — `main.ts` (filter registration), `manager.ts` (sidebar/toolbar badges via `storybook-addon-tag-badges`), and `src/Introduction.mdx` (homepage legend) all derive from it.
- **MDX docs & folders:** tag a docs page with `<Meta tags={['stable']} />`. A folder's badge is the **intersection** of its children's tags, so every direct child must share a status for the folder to show it.
- **Enforced:** `src/maturity-tags.spec.ts` fails if any `*.stories.{ts,tsx}` is missing a status or declares more than one.

## Tech Stack (beyond what package.json shows)

React 19, the version PMM UI runs: the `react` and `react-dom` peer ranges match `apps/pmm`, and a spec keeps them equal. TypeScript strict (`react-jsx` transform). Rollup bundles to ESM with sourcemaps; peer deps (MUI, Emotion, React, `react-hook-form`) are externalized. The theme names Poppins and Roboto Mono, and the PMM theme Inter; the `@fontsource/*` dependencies are declared but not imported, so consumers load fonts themselves (see `AGENTS.md`).

Charts (`src/components/charts/`) build on `@mui/x-charts` 9, a required peer and the only MUI X package on 9 (the date pickers stay on MUI X 7, so `@mui/x-internals` is installed twice; that is expected). It is MIT, and so are its dependencies (ISC for the bundled d3). **Never add or import `@mui/x-charts-pro` or `@mui/x-charts-premium`, or any other `@mui/x-*-pro`/`-premium` package**: they are commercial and need a license key. `src/package-manifest.spec.ts` fails if `package.json` lists one. Chart marks read colors as `theme.palette.charts.chart1` to `chart7` or `primary`, never literals (helpers in `src/design/chart-colors.ts`). BaseTheme also sets them as the default series colors of every `@mui/x-charts` chart (`MuiChartsDataProvider`); `src/design/themes/chart-palette.spec.ts` checks their contrast and pins the light-mode chart colors that are below 3:1 today, so a token change has to update that list on purpose.

## MUI Conventions

The "Naming and layout conventions" in `AGENTS.md` (`component` not `as`, `gap` not `spacing`, theme keys not literals) are binding for library code too.

### Imports — prefer path imports over barrels

Barrel imports (`@mui/material`, `@mui/icons-material`) hurt dev startup/rebuild most, not just bundle size. Use default path imports (matches MUI docs).

- **Components:** `import Button from '@mui/material/Button'` — not `import { Button } from '@mui/material'`.
- **Icons:** `import Delete from '@mui/icons-material/Delete'` — not the barrel.
- **Migrate existing barrels:** `npx @mui/codemod@latest v5.0.0/path-imports <path>`.
- **Optional lint guard:** oxlint's `no-restricted-imports` with `{ "regex": "^@mui/[^/]+$" }` would block package-root barrels only; `ui/oxlintrc.json` doesn't enable it yet.
- **VS Code nudge:** `typescript.preferences.autoImportSpecifierExcludeRegexes: ["^@mui/[^/]+$"]` in `.vscode/settings.json`.

### Theme overrides — gotchas

- **Child themes use `mergeThemeOptions`, not raw `deepmerge`.** PMM/SEP extend BaseTheme via `mergeThemeOptions` (`src/design/merge-theme-options.ts`): it composes `styleOverrides` (child wins per-key, base slots survive) and concatenates `variants` base-first (child cascades last). Use `mergeThemeOptions(baseThemeOptions(mode), newOptions)`; never raw `deepmerge`. Array slots other than `variants` are still replaced — extend `mergeThemeOptions` if a new array slot must compose.
- **MUI v7 drives hover backgrounds via CSS custom properties.** E.g. `IconButton`'s hover bg is `var(--IconButton-hoverBg)`, set per-variant. Override by setting the CSS var on the right slot (e.g. `"--IconButton-hoverBg": theme.palette.action.hover` in `colorSecondary`), not `"&:hover": { backgroundColor: ... }`. Grep `--{Component}-` in MUI source first.

## Design Constraints (non-obvious — verify before "normalizing")

### Line heights

- Every line height is a unitless ratio (never px, rem or em) that lands on a whole pixel: target px ÷ font px, with the fourth decimal rounded **up** (14px text on an 18px line is `1.2858`, not `1.2857`). Chrome floors line heights to 1/64px, so a ratio a hair below the target renders a fraction short and stacked rows drift.
- A responsive variant sets `lineHeight` inside each breakpoint block next to its `fontSize`, since one ratio cannot land two sizes on whole pixels. Don't "normalize" ratios like `1.069` back to a shared `1.0625`; `src/design/themes/base/typography.spec.ts` checks every variant at every breakpoint in all three themes.

### Chip

- Outlined uses `palette.[color].light` for text + border — except `warning`, which uses `warning.main`. `warning.light` is a yellow/gold hue with insufficient contrast on light backgrounds; `main` is the smallest step that holds. Don't normalize warning to `light` — it's a perceptual constraint.
- Filled uses the `palette.[color].surface` token (not MUI-standard). Don't refactor `surface` to `.light`/`.main` — those are reserved for borders/icons and have a different perceptual role.

### NavItem

The `<Box sx={{ mr: -1.75 }} />` rendered when no `icon` is passed is intentional — it pulls the label over to the icon column, so an icon-less row reads as aligned with the icon mass of its siblings rather than with their labels.

### Tooltip

- Tooltips render in the **inverted** app mode (light app → dark tooltip surface, dark app → light tooltip surface). Don't add per-theme tooltip overrides — change `BaseTheme` instead where possible. `MuiChartsTooltip` follows the same surface, so chart tooltips match.
- Link styling inside tooltips lives as a nested `& .MuiLink-root` rule _inside_ the tooltip override, **not** in `MuiLink.styleOverrides`. Don't move link styles back to `MuiLink`.

### Action token model (state colors)

Two parallel layers, intentionally distinct — don't collapse them:

- **`palette.action.{active,hover,selected,disabled,focus}`** = neutral state tints, brand-black-tinted in all themes; used wherever the surface is default-colored.
- **`palette.primary.{hover,selected,focus,focusVisible,outlinedBorder}`** = state tints for _primary-colored_ surfaces. Identical to `action.*` in Base (both brand-black) but diverges in PMM/SEP (purple).
- Per-mode opacity is mandatory: dark mode uses higher alpha (8% hover vs 4% light, 16% selected vs 8% light, 15% disabled/focus vs 12% light), wired through `tokens.action.{hoverOpacity,selectedOpacity,disabledOpacity,focusOpacity}` so MUI's `alpha(...)` calculations stay in sync.

### Theme extension contract

PMM and SEP extend BaseTheme with `mergeThemeOptions` (see MUI Conventions). Child themes may override any `styleOverrides` slot and add `variants` — both compose with Base, so baseline styles are always respected and the child wins only on genuine conflicts. Shared behavior belongs in BaseTheme; brand-specific tweaks belong in PMM/SEP.

## Code Comments (CRITICAL)

- Prefer no comment; code should be self-explanatory. One short line where a comment is genuinely needed — never paragraph-style docblocks for obvious logic.
- If a comment needs more than ~150 characters, refactor or move the explanation to the PR/commit — not source.
- Comment only non-obvious caveats worth flagging. Applies to `//` and `/* */` in TypeScript/TSX.
