# Peak UI — guide for AI coding agents

This guide explains how to use Peak UI correctly inside an app that depends on it. It contains rules and boundaries only; `llms.txt` next to this file indexes every export with a one-line purpose, and the full catalog lives in Storybook.

Working on Peak UI itself (`ui/packages/peak-ui` in the `percona/pmm` repository), i.e., contributing to it? Then read the `CONTRIBUTING.md` file instead.

## What Peak UI is

`@percona/peak-ui` is Percona's React component library built on top of **MUI**. It ships:

- a Percona theme (light + dark) with design tokens,
- a theme wrapper every app must mount once,
- form inputs pre-wired to **react-hook-form**,
- a small set of composite components that add behavior on top of MUI.

Storybook is the definitive, coded source of truth: **https://main--6a31152ea29e3a78e1060595.chromatic.com/**. Components carry a maturity tag there; do not build new work on ones marked `deprecated`.

## Where Peak UI ends and MUI begins

- **Peak UI does not re-export MUI.** Buttons, layout (`Box`, `Stack`, `Grid`), `Typography`, menus, alerts, etc. come from `@mui/material`; icons from `@mui/icons-material`.
- **Peak UI exports only what adds value over MUI.** Before writing a component, check whether `@percona/peak-ui` already exports it (`llms.txt` lists every export with its purpose). If it does, use it. If not, use MUI directly — the Peak UI theme already styles every MUI component to "look like Percona".
- **Never hand-style MUI to "look like Percona", and never override the theme in the app.** No hex colors, no custom fonts, no border radius tweaks. If something looks off, the theme is wrong or missing: do not patch it locally; ask the user what to do or help them file an issue against Peak UI.
- **Import from the package root only:** `import { TextInput } from '@percona/peak-ui'`. Never deep-import from `@percona/peak-ui/dist/...`.
- **Customize through the exposed surface.** Peak UI components expose dedicated `*Props` slot props for the MUI component they wrap (for example `textFieldProps`), and some also accept `sx`; many expose only the slots, so check the props type. Do not target internal class names or wrap a Peak UI component just to restyle it.

## Theme wrapper (required, exactly once)

```tsx
import { ThemeContextProvider, pmmThemeOptions } from '@percona/peak-ui';

export const Root = () => (
  <ThemeContextProvider
    themeOptions={pmmThemeOptions}
    saveColorModeOnLocalStorage
  >
    <App />
  </ThemeContextProvider>
);
```

- `ThemeContextProvider` creates the MUI theme, renders `CssBaseline`, and manages light/dark mode. **Do not add your own `ThemeProvider`, `createTheme`, or `CssBaseline`** on top of it.
- Pick one theme option: `baseThemeOptions` (Percona default), `pmmThemeOptions` (Percona Monitoring and Management), `sepThemeOptions` (Services Enablement Platform, SEP). Each is a function of the palette mode, `(mode: 'light' | 'dark') => ThemeOptions`; pass the function itself, do not call it.
- Toggle or read the color mode via `ColorModeContext`: `const { colorMode, toggleColorMode } = useContext(ColorModeContext)`. `saveColorModeOnLocalStorage` persists the choice.
- Read design values from the theme (`useTheme()`, or `sx={{ color: 'text.secondary', p: 2 }}`), never from hard-coded literals. Spacing is in theme units (`gap: 2` = 16px).

## App-side setup Peak UI leaves to you

- **Fonts.** The theme names Poppins (weights 400, 500, 600, 700) and Roboto Mono (weight 450, so use the variable font) but does not load them. Load them once at your app entry with your own font packages (e.g. `@fontsource/poppins` and `@fontsource-variable/roboto-mono`) or a Google Fonts `<link>`. Do not import Peak UI's own `@fontsource/*` dependencies; they are transitive and not part of its contract.
- **Date/time inputs** need MUI X's `LocalizationProvider` with a date adapter (e.g. `AdapterDateFnsV3`) above them.
- **Snackbars.** notistack is a peer dependency. Register `NotistackMuiSnackbar` as the notistack `Components` renderer so toasts use MUI `Alert`.

## Form inputs and react-hook-form

Form inputs exported by Peak UI bind to react-hook-form through their `name`; they read the form from context or from an explicit `control`.

```tsx
import { FormProvider, useForm } from 'react-hook-form';
import { TextInput } from '@percona/peak-ui';

type Values = { host: string };

const methods = useForm<Values>({ defaultValues: { host: '' } });

<FormProvider {...methods}>
  <TextInput<Values>
    name="host"
    label="Host"
    isRequired
    controllerProps={{ rules: { required: 'Host is required' } }}
    textFieldProps={{ placeholder: 'db.example.com' }}
  />
</FormProvider>;
```

- `name` is required and is the react-hook-form field path. Wrap inputs in `FormProvider` (preferred) or pass `control` explicitly. Never render an input outside both.
- **Do not pass `value`, `onChange`, or `defaultValue`.** The Controller owns them; set defaults in `useForm({ defaultValues })`.
- **TextInput transforms:** a `textFieldProps.onChange` that returns a string or number stores that instead of the typed text (e.g. `(e) => e.target.value.toUpperCase()`); any other result, including `null`, `undefined` or a promise, stores the typed text, so return `''` to clear. A `textFieldProps.onBlur` must return the text to store.
- **Validation belongs to react-hook-form:** `controllerProps={{ rules }}` or a resolver (zod, yup). Text-style inputs show the field error as helper text; toggle-style inputs (checkbox, switch, radio, toggle group) do not surface it, so render the error yourself. `isRequired` only adds the asterisk and `required` attribute; it does not validate.
- Props for the wrapped MUI input go through its slot prop (`textFieldProps`, `selectFieldProps`, `slotProps`, ...), never spread onto the Peak UI component.
- Inputs are generic over your form values; type them (`<TextInput<Values> name="host" />`) so `name` is checked.

## Table URL state

`usePerconaTableUrlState` keeps a table's filters, search, sorting and pagination in the URL. It tells its own writes apart from other navigations by watching `searchParams`, so pass a new `searchParams` object for every navigation, including one that leaves the URL unchanged. With React Router, memoize it on the location from `useLocation()` and take the setter from `useSearchParams`:

```tsx
import { useMemo } from 'react';
import { useLocation, useSearchParams } from 'react-router-dom';
import { usePerconaTableUrlState } from '@percona/peak-ui';

const [, setSearchParams] = useSearchParams();
const location = useLocation();
const searchParams = useMemo(
  () => new URLSearchParams(location.search),
  [location]
);
const { tableProps } = usePerconaTableUrlState({
  searchParams,
  setSearchParams,
});
```

- **Do not pass the `searchParams` from `useSearchParams`.** React Router keeps that object while the search string is unchanged, so the hook can miss a write that landed and hold back a value typed again until the URL changes.
- Give each table on a page its own `paramPrefix`, and spread `tableProps` into `Table`.

## Naming and layout conventions

- **Polymorphic prop is `component`, not `as`:** `<Typography component="h1">`, `<Button component={RouterLink} to="/x">`.
- **Space siblings with `gap`, not `spacing`:** `sx={{ display: 'flex', gap: 2 }}` on the parent rather than `Stack spacing`, `Grid spacing`, or margins on children. (`PageContainer` is the exception: it is a `Stack` and exposes `spacing`.)
- Color and typography come from theme keys (`'primary.main'`, `variant="body2"`), not from CSS literals.

## Packaging and peer dependencies

- The package is published as ESM only (`"type": "module"`); there is no CommonJS build.
- React, MUI, Emotion, notistack, and react-hook-form are peer dependencies, not bundled; the app installs them. The install command lives in the package `README.md` (also in `node_modules/@percona/peak-ui`), and the authoritative list is `peerDependencies` in `package.json`. Add a date adapter (e.g. `date-fns`) if you use date/time inputs.
- Install `@mui/x-charts` 9, the MIT package, even if you don't use the chart components: the package entry and the theme import it, so any import from Peak UI fails without it. Date pickers stay on MUI X 7, which is fine. Never install `@mui/x-charts-pro` or `@mui/x-charts-premium`: they are commercial and need a license key. Under a Peak theme, `@mui/x-charts` charts you render yourself already default to the brand chart colors and the inverted tooltip; pass `color` on a series only to pick a specific one.

## Links

- Export index, one line per export: `llms.txt` in this package, or https://github.com/percona/pmm/blob/main/ui/packages/peak-ui/llms.txt
- Storybook (components, tokens, usage): https://main--6a31152ea29e3a78e1060595.chromatic.com/
- Source: https://github.com/percona/pmm/tree/main/ui/packages/peak-ui
- Issues: https://perconadev.atlassian.net/projects/PMM
- Figma kit (design intent): https://www.figma.com/design/08jGF3GZAUGmazlQtk0UQk/Peak-Design-Kit
- MUI docs: https://mui.com/material-ui/
