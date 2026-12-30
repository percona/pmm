import {
  PaletteMode,
  ThemeOptions,
  createTheme,
  getContrastRatio,
} from '@mui/material';
import { mergeThemeOptions } from '../../merge-theme-options';

import { dialogClasses } from '@mui/material/Dialog';
import { iconButtonClasses } from '@mui/material/IconButton';
import { inputBaseClasses } from '@mui/material/InputBase';
import { listItemIconClasses } from '@mui/material/ListItemIcon';
import { listItemButtonClasses } from '@mui/material/ListItemButton';
import { outlinedInputClasses } from '@mui/material/OutlinedInput';
import { tableCellClasses } from '@mui/material/TableCell';
import baseThemeOptions, { primitives } from '../base';
import { pmmColorTokens } from './pmm-color-tokens';

// PMM Primary color tokens
export const pmmPrimaryLight = {
  dark: primitives.primary.purple[800],
  main: primitives.primary.purple[600],
  light: primitives.primary.purple[400],
  contrastText: primitives.pure.white,
  hover: 'rgba(101, 61, 244, 0.04)',
  selected: 'rgba(101, 61, 244, 0.08)',
  focus: 'rgba(101, 61, 244, 0.12)',
  focusVisible: 'rgba(101, 61, 244, 0.3)',
  outlinedBorder: 'rgba(101, 61, 244, 0.5)',
};
export const pmmPrimaryDark = {
  dark: primitives.primary.purple[400],
  main: primitives.primary.purple[300],
  light: primitives.primary.purple[200],
  contrastText: primitives.pure.black,
  hover: 'rgba(182, 178, 255, 0.08)',
  selected: 'rgba(182, 178, 255, 0.20)',
  focus: 'rgba(182, 178, 255, 0.30)',
  focusVisible: 'rgba(182, 178, 255, 0.5)',
  outlinedBorder: 'rgba(182, 178, 255, 0.75)',
};

const readableOn = (background: string) =>
  getContrastRatio(primitives.pure.white, background) >=
  getContrastRatio(primitives.pure.black, background)
    ? primitives.pure.white
    : primitives.pure.black;

const fontBody =
  "'Inter', 'Inter Variable', -apple-system, BlinkMacSystemFont, 'Segoe UI', 'Helvetica Neue', Arial, sans-serif";

// Base headings carry per-breakpoint sizes; the same media keys must be overridden or they win.
const { breakpoints } = createTheme();
const heading = (
  fontSize: string,
  lineHeight: string,
  letterSpacing = '-0.01em'
) => ({
  fontSize,
  lineHeight,
  letterSpacing,
  [breakpoints.down('sm')]: { fontSize, lineHeight, letterSpacing },
  [breakpoints.up('sm')]: { fontSize, lineHeight, letterSpacing },
});

// The only shadow left: surfaces that float above the page.
const FLOATING_SHADOW = {
  light:
    '0px 1px 2px rgba(20, 18, 24, 0.06), 0px 8px 24px rgba(20, 18, 24, 0.12)',
  dark: '0px 1px 2px rgba(0, 0, 0, 0.3), 0px 8px 24px rgba(0, 0, 0, 0.45)',
};

const pmmThemeOptions = (mode: PaletteMode): ThemeOptions => {
  const tokens = pmmColorTokens[mode];
  const primary = mode === 'light' ? pmmPrimaryLight : pmmPrimaryDark;
  const baseOptions = baseThemeOptions(mode);

  const newOptions: ThemeOptions = {
    palette: {
      mode,
      primary,
      background: { default: tokens.canvas, paper: tokens.surface },
      surfaces: { low: tokens.canvas, high: tokens.surface },
      text: {
        primary: tokens.text,
        secondary: tokens.textSecondary,
        disabled: tokens.textDisabled,
      },
      divider: tokens.border,
      dividers: {
        divider: tokens.border,
        dividerStrong: tokens.borderStrong,
        dividerStronger: tokens.text,
        contour: tokens.border,
      },
      action: {
        active: tokens.text,
        hover: tokens.hover,
        selected: tokens.selected,
      },
      // The base red is below 4.5:1 as text on the charcoal surface.
      ...(mode === 'dark' && { error: { main: primitives.tech.redis[400] } }),
    },
    // Sm rounds menu items, Md buttons, inputs and papers, Lg cards, dialogs and tables.
    // borderRadius keeps the base 5px, since it scales every numeric sx borderRadius.
    shape: { borderRadiusSm: 6, borderRadiusLg: 12 },
    // Menus, tooltips, pickers and dialogs start at elevation 8.
    shadows: baseOptions.shadows?.map((shadow, elevation) =>
      elevation >= 8 ? FLOATING_SHADOW[mode] : shadow
    ) as ThemeOptions['shadows'],
    // Line heights are ratios that land on whole pixels.
    typography: {
      fontFamily: fontBody,
      h1: heading('2rem', '1.1875', '-0.02em'),
      h2: heading('1.75rem', '1.2143', '-0.02em'),
      h3: heading('1.5rem', '1.25'),
      h4: heading('1.5rem', '1.25'),
      h5: heading('1.0625rem', '1.353', '0'),
      h6: heading('0.9375rem', '1.4', '0'),
      subHead1: { fontSize: '1rem', lineHeight: '1.375' },
      subHead2: { fontSize: '0.875rem', lineHeight: '1.4286' },
      sectionHeading: { fontSize: '0.9375rem', lineHeight: '1.4' },
      body1: { fontSize: '0.875rem', lineHeight: '1.5' },
      body2: { fontSize: '0.8125rem', lineHeight: '1.5385' },
      caption: { fontSize: '0.75rem', lineHeight: '1.4167' },
      button: {
        fontFamily: fontBody,
        fontWeight: 500,
        fontSize: '0.8125rem',
        lineHeight: '1.3847',
      },
      menuText: {
        fontFamily: fontBody,
        fontWeight: 500,
        fontSize: '0.8125rem',
        lineHeight: '1.3847',
      },
      inputText: { fontSize: '0.875rem', lineHeight: '1.5' },
      inputLabel: { fontSize: '0.75rem' },
      helperText: { fontWeight: 400, fontSize: '0.75rem' },
    },
    components: {
      MuiCssBaseline: {
        styleOverrides: (theme) => ({
          html: {
            backgroundColor: theme.palette.background.default,
          },
          body: {
            backgroundColor: theme.palette.background.default,
          },
          'code:not(pre code)': {
            color: tokens.textSecondary,
            backgroundColor: tokens.hover,
            borderColor: tokens.border,
          },
        }),
      },
      MuiInputBase: {
        styleOverrides: {
          root: ({ theme }) => ({
            fontSize: theme.typography.inputText.fontSize,
            lineHeight: theme.typography.inputText.lineHeight,
          }),
          input: {
            '&::placeholder': { color: tokens.textSecondary, opacity: 1 },
          },
        },
      },
      MuiButton: {
        styleOverrides: {
          root: ({ ownerState, theme }) => {
            const size = ownerState.size ?? 'medium';
            const variant = ownerState.variant ?? 'text';
            const sidePadding =
              variant === 'contained' || variant === 'outlined'
                ? { large: 18, medium: 14, small: 10 }
                : { large: 12, medium: 10, small: 8 };
            // Contained keeps a transparent border so it lines up with outlined.
            const hairline =
              variant === 'contained' || variant === 'outlined'
                ? {
                    borderWidth: 1,
                    '&:hover': { borderWidth: 1 },
                    '&.Mui-disabled': { borderWidth: 1 },
                  }
                : {};
            const tone =
              ownerState.color && ownerState.color !== 'inherit'
                ? theme.palette[ownerState.color]
                : theme.palette.primary;
            // Each color hovers to its own dark shade, under a label that stays readable.
            const fill =
              variant === 'contained' && ownerState.color !== 'inherit'
                ? {
                    color: readableOn(tone.main),
                    '&:hover': {
                      backgroundColor: tone.dark,
                      color: readableOn(tone.dark),
                    },
                  }
                : {};
            return {
              ...fill,
              borderRadius: theme.shape.borderRadiusMd,
              minHeight: { large: 40, medium: 36, small: 30 }[size],
              padding: `4px ${sidePadding[size]}px`,
              // Large keeps its 16px line at 14px text; medium and small stay on 14px lines.
              ...(size === 'large'
                ? { fontSize: 14, lineHeight: 1.1429 }
                : { fontSize: 13 }),
              ...hairline,
              boxShadow: 'none',
              '&:hover': {
                ...fill['&:hover'],
                ...hairline['&:hover'],
                boxShadow: 'none',
              },
              // MUI raises contained buttons when pressed or focused; focus gets an outline instead.
              '&:active': { boxShadow: 'none' },
              '&.Mui-focusVisible': {
                boxShadow: 'none',
                ...(variant === 'contained' && {
                  outline: `2px solid ${theme.palette.primary.focusVisible}`,
                  outlineOffset: 2,
                }),
              },
            };
          },
        },
      },
      MuiIconButton: {
        styleOverrides: {
          sizeSmall: { width: 28, height: 28, padding: 6 },
          sizeMedium: { width: 32, height: 32, padding: 6 },
          sizeLarge: { width: 36, height: 36, padding: 6 },
        },
      },
      MuiButtonGroup: {
        styleOverrides: {
          root: ({ theme }) => ({ borderRadius: theme.shape.borderRadiusMd }),
          // Neighbours overlap by one border, now 1px.
          grouped: {
            '&:not(:last-of-type)': { marginLeft: '-1px' },
            '&:not(:first-of-type)': { marginLeft: '-1px' },
          },
        },
      },
      // Medium fields are 40px high and small ones 32px, around a 21px text line.
      MuiOutlinedInput: {
        styleOverrides: {
          root: ({ theme, ownerState }) => ({
            borderRadius: theme.shape.borderRadiusMd,
            // Focus keeps its 2px outline so it stays easy to spot.
            [`& .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
              borderColor: tokens.controlBorder,
            },
            [`&:hover .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
              borderColor: tokens.textSecondary,
            },
            [`&.Mui-disabled .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
            },
            [`&.Mui-error:not(.Mui-focused) .${outlinedInputClasses.notchedOutline}`]:
              {
                borderWidth: 1,
              },
            ...(ownerState.multiline && {
              padding:
                ownerState.size === 'small' ? '5.5px 12px' : '9.5px 12px',
            }),
          }),
          input: {
            [`&:not(.${inputBaseClasses.inputMultiline})`]: {
              padding: '9.5px 12px',
            },
          },
          inputSizeSmall: {
            [`&:not(.${inputBaseClasses.inputMultiline})`]: {
              padding: '5.5px 12px',
            },
          },
        },
      },
      MuiInputLabel: {
        styleOverrides: {
          root: {
            '&:not(.MuiInputLabel-shrink)': {
              transform: 'translate(12px, 9.5px) scale(1)',
              '&.MuiInputLabel-sizeSmall': {
                transform: 'translate(12px, 5.5px) scale(1)',
              },
            },
          },
        },
      },
      MuiAutocomplete: {
        styleOverrides: {
          // MUI pads the field around its own input; trim it to the plain field's height.
          inputRoot: {
            paddingTop: 2,
            paddingBottom: 2,
            [`&.${inputBaseClasses.sizeSmall}`]: {
              paddingTop: 3,
              paddingBottom: 3,
            },
          },
          // A 32px chip with MUI's 3px margins would make the field 42px.
          tag: { marginTop: 2, marginBottom: 2 },
          paper: ({ theme }) => ({ boxShadow: theme.shadows[8] }),
        },
      },
      MuiMenuItem: {
        styleOverrides: {
          root: ({ theme, ownerState }) => ({
            fontSize: theme.typography.body2.fontSize,
            lineHeight: theme.typography.body2.lineHeight,
            borderRadius: theme.shape.borderRadiusSm,
            margin: '0 4px',
            ...(!ownerState.dense && {
              [theme.breakpoints.up('sm')]: { minHeight: 34 },
            }),
          }),
        },
      },
      MuiTabs: {
        styleOverrides: {
          root: {
            minHeight: 40,
            '.MuiButtonBase-root': {
              fontSize: '0.8125rem',
              lineHeight: '1.2308',
              padding: '10px 12px',
            },
          },
        },
      },
      MuiTab: {
        styleOverrides: {
          root: { fontWeight: 500, minHeight: 40 },
        },
      },
      MuiTableCell: {
        styleOverrides: {
          root: { fontSize: '0.8125rem' },
          sizeMedium: { padding: '10px 12px' },
          sizeSmall: { padding: '6px 12px' },
          // Nested under the body so it outranks the peak-ui Table's body1 and material-react-table's padding.
          body: ({ theme }) => ({
            '.MuiTableBody-root &': {
              fontSize: theme.typography.body2.fontSize,
              lineHeight: theme.typography.body2.lineHeight,
            },
            '.MuiTableBody-root &:not(.Mui-TableBodyCell-DetailPanel)': {
              padding: '10px 12px',
              '&.MuiTableCell-sizeSmall': { padding: '6px 12px' },
              // A 40px icon button would make the row taller than its text.
              '&:has(.MuiIconButton-root)': {
                paddingTop: 4,
                paddingBottom: 4,
              },
            },
          }),
          // Nested under the head so it outranks material-react-table's own sx on header cells.
          head: {
            '.MuiTableHead-root &': {
              fontSize: '0.75rem',
              fontWeight: 500,
              paddingLeft: 12,
              paddingRight: 12,
              backgroundColor: tokens.surfaceSubtle,
            },
          },
        },
      },
      // Framed like a card; the frame closes the table, so its last row needs no line of its own.
      MuiTableContainer: {
        styleOverrides: {
          root: ({ theme }) => ({
            border: `1px solid ${theme.palette.dividers?.divider}`,
            borderRadius: theme.shape.borderRadiusLg,
            [`& tr:last-child > .${tableCellClasses.body}`]: {
              borderBottom: 0,
            },
          }),
        },
      },
      MuiTableRow: {
        styleOverrides: {
          root: {
            // Nested under the body so it outranks the row tints the table sets through sx.
            '.MuiTableBody-root &:hover > td': {
              backgroundColor: tokens.hover,
              '&::after': { backgroundColor: 'transparent' },
            },
            '.MuiTableBody-root &.Mui-selected > td, .MuiTableBody-root &.Mui-selected:hover > td':
              {
                backgroundColor: tokens.selected,
                '&::after': { backgroundColor: 'transparent' },
              },
          },
        },
      },
      MuiAlert: {
        styleOverrides: {
          root: ({ theme }) => ({
            ...theme.typography.body2,
            borderRadius: theme.shape.borderRadiusMd,
          }),
        },
      },
      MuiPaper: {
        styleOverrides: {
          rounded: ({ theme }) => ({
            borderRadius: theme.shape.borderRadiusMd,
          }),
          // Dark mode keeps the surface color instead of MUI's lighter overlay per elevation.
          elevation: { backgroundImage: 'none' },
        },
      },
      MuiPopover: {
        styleOverrides: {
          paper: ({ theme }) => ({ boxShadow: theme.shadows[8] }),
        },
      },
      MuiDialog: {
        styleOverrides: {
          paper: ({ theme }) => ({
            borderRadius: theme.shape.borderRadiusLg,
            border: `1px solid ${theme.palette.dividers?.divider}`,
            boxShadow: theme.shadows[24],
            // Full-screen dialogs fill the window edge to edge.
            [`&.${dialogClasses.paperFullScreen}`]: {
              borderRadius: 0,
              border: 0,
            },
          }),
        },
      },
      // The base link blue is below 4.5:1 on the light canvas.
      ...(mode === 'light' && {
        MuiLink: {
          styleOverrides: {
            root: {
              color: primitives.tech.kubernetes[700],
              textDecorationColor: primitives.tech.kubernetes[700],
            },
          },
        },
      }),
      MuiAccordion: {
        styleOverrides: { root: { borderColor: tokens.border } },
      },
      // The base's lighter outlined tones are below 4.5:1 on light surfaces.
      ...(mode === 'light' && {
        MuiChip: {
          styleOverrides: {
            outlined: ({ theme, ownerState: { color } }) => {
              if (!color || color === 'default') {
                return {};
              }
              const tone =
                color === 'warning'
                  ? theme.palette.warning.dark
                  : theme.palette[color].main;
              return { color: tone, borderColor: tone };
            },
          },
        },
      }),
      MuiToggleButton: {
        styleOverrides: { root: { borderColor: tokens.controlBorder } },
      },
      MuiSwitch: {
        styleOverrides: {
          track: { backgroundColor: tokens.controlBorder, opacity: 1 },
        },
      },
      MuiAppBar: {
        styleOverrides: {
          root: () => ({
            color: primitives.primary.black[50],
            backgroundColor: primitives.primary.black[800],
          }),
        },
      },
      MuiToggleButtonGroup: {
        styleOverrides: {
          root: ({ theme }) => ({
            [theme.breakpoints.down('sm')]: {
              flexDirection: 'column',
            },
          }),
        },
      },
      MuiLinearProgress: {
        styleOverrides: {
          root: ({ theme }) => ({
            height: 6,
            borderRadius: theme.shape.borderRadiusFull,
            backgroundColor: theme.palette.dividers?.divider,
          }),
          bar: ({ theme }) => ({
            borderRadius: theme.shape.borderRadiusFull,
            backgroundColor: theme.palette.primary.main,
          }),
        },
      },
      MuiBadge: {
        styleOverrides: {
          colorWarning: ({ theme }) => ({
            backgroundColor: theme.palette.warning.light,
            color:
              theme.palette.mode === 'light'
                ? theme.palette.common.white
                : theme.palette.warning.contrastText,
          }),
        },
      },
      MuiCard: {
        defaultProps: {
          variant: 'outlined',
        },
        styleOverrides: {
          root: ({ theme }) => ({ borderRadius: theme.shape.borderRadiusLg }),
        },
      },
      MuiDrawer: {
        styleOverrides: {
          root: {
            [`.${iconButtonClasses.root}:hover`]: {
              color: primary.main,
              backgroundColor: primary.hover,
            },
            // Keyboard focus only: a mouse click must not leave the button tinted.
            [`.${iconButtonClasses.root}:focus-visible`]: {
              color: primary.main,
              backgroundColor: primary.focus,
            },
          },
        },
      },
      MuiListItemButton: {
        styleOverrides: {
          root: {
            // Keyboard focus only, so a clicked item doesn't keep a hover look.
            [`&:hover, &.${listItemButtonClasses.focusVisible}`]: {
              color: primary.main,
              backgroundColor: primary.hover,

              [`.${listItemIconClasses.root}`]: {
                color: primary.main,
              },

              [`&.${listItemButtonClasses.selected}`]: {
                color: primary.main,
                backgroundColor: primary.selected,
              },
            },
          },
        },
      },
      MuiDialogTitle: {
        styleOverrides: {
          root: {
            padding: '16px 20px 0',
          },
        },
      },
      MuiDialogContent: {
        styleOverrides: {
          root: {
            padding: '12px 20px',
            paddingTop: '12px !important',
          },
        },
      },
      MuiDialogActions: {
        styleOverrides: {
          root: {
            padding: '0 20px 16px',
          },
        },
      },
    },
  };

  return mergeThemeOptions(baseOptions, newOptions);
};

export default pmmThemeOptions;
