import { PaletteMode, ThemeOptions, createTheme } from '@mui/material';
import { inputBaseClasses } from '@mui/material/InputBase';
import { outlinedInputClasses } from '@mui/material/OutlinedInput';
import { tabClasses } from '@mui/material/Tab';
import { tableCellClasses } from '@mui/material/TableCell';
import { mergeThemeOptions } from '../../merge-theme-options';
import pmmThemeOptions from '../pmm';

// Prototype of a denser, flatter PMM look: warm neutrals, 14px Inter body text, 8/12px radii,
// 1px hairlines and shadows only on floating surfaces. Built on top of the PMM theme.

const fontBody =
  "'Inter', 'Inter Variable', -apple-system, BlinkMacSystemFont, 'Segoe UI', 'Helvetica Neue', Arial, sans-serif";

// Neutrals and surfaces, also mirrored into Grafana's theme by pmm-compat.
export const pmmRefreshTokens = {
  light: {
    canvas: '#FBFAF9',
    surface: '#FFFFFF',
    surfaceSubtle: '#F4F3F3',
    border: '#E5E3E3',
    borderStrong: '#CFCCCC',
    text: '#282727',
    textSecondary: '#6B6767',
    textDisabled: '#A19D9D',
    hover: 'rgba(40, 39, 39, 0.04)',
    selected: 'rgba(40, 39, 39, 0.07)',
  },
  dark: {
    canvas: '#1D1C1C',
    surface: '#262525',
    surfaceSubtle: '#2E2D2D',
    border: '#3B3939',
    borderStrong: '#555252',
    text: '#ECEBEA',
    textSecondary: '#A9A5A4',
    textDisabled: '#7A7676',
    hover: 'rgba(236, 235, 234, 0.06)',
    selected: 'rgba(236, 235, 234, 0.1)',
  },
  radius: { sm: 6, md: 8, lg: 12 },
} as const;

// Base headings carry per-breakpoint sizes; the same media keys must be overridden or they win.
const { breakpoints } = createTheme();
const heading = (
  fontSize: string,
  lineHeight: number,
  letterSpacing = '-0.01em'
) => ({
  fontSize,
  lineHeight,
  letterSpacing,
  [breakpoints.down('sm')]: { fontSize, lineHeight, letterSpacing },
  [breakpoints.up('sm')]: { fontSize, lineHeight, letterSpacing },
});

const FLOATING_SHADOW =
  '0px 1px 2px rgba(20, 18, 24, 0.06), 0px 8px 24px rgba(20, 18, 24, 0.12)';
const FLOATING_SHADOW_DARK =
  '0px 1px 2px rgba(0, 0, 0, 0.3), 0px 8px 24px rgba(0, 0, 0, 0.45)';

const pmmRefreshThemeOptions = (mode: PaletteMode): ThemeOptions => {
  const t = pmmRefreshTokens[mode];
  const { radius } = pmmRefreshTokens;
  const floating = mode === 'light' ? FLOATING_SHADOW : FLOATING_SHADOW_DARK;

  const refresh: ThemeOptions = {
    palette: {
      background: { default: t.canvas, paper: t.surface },
      surfaces: { low: t.canvas, high: t.surface },
      text: {
        primary: t.text,
        secondary: t.textSecondary,
        disabled: t.textDisabled,
      },
      divider: t.border,
      dividers: {
        divider: t.border,
        dividerStrong: t.borderStrong,
        dividerStronger: t.textSecondary,
        contour: t.border,
      },
      action: { hover: t.hover, selected: t.selected },
    },
    shape: { borderRadius: radius.md },
    typography: {
      fontFamily: fontBody,
      h1: heading('2rem', 1.2, '-0.02em'),
      h2: heading('1.75rem', 1.2, '-0.02em'),
      h3: heading('1.5rem', 1.25),
      h4: heading('1.5rem', 1.25),
      h5: heading('1.0625rem', 1.35, '0'),
      h6: heading('0.9375rem', 1.4, '0'),
      subHead1: { fontSize: '1rem', lineHeight: 1.4 },
      subHead2: { fontSize: '0.875rem', lineHeight: 1.4 },
      sectionHeading: { fontSize: '0.9375rem', lineHeight: 1.4 },
      body1: { fontSize: '0.875rem', lineHeight: 1.5 },
      body2: { fontSize: '0.8125rem', lineHeight: 1.5 },
      caption: { fontSize: '0.75rem', lineHeight: 1.4 },
      button: {
        fontFamily: fontBody,
        fontWeight: 500,
        fontSize: '0.8125rem',
        lineHeight: 1.4,
      },
      menuText: {
        fontFamily: fontBody,
        fontWeight: 500,
        fontSize: '0.8125rem',
      },
      inputText: { fontSize: '0.875rem', lineHeight: 1.5 },
      inputLabel: { fontSize: '0.75rem' },
      helperText: { fontWeight: 400, fontSize: '0.75rem' },
    },
    components: {
      MuiInputBase: {
        styleOverrides: {
          root: { fontSize: '0.875rem' },
        },
      },
      MuiIconButton: {
        styleOverrides: {
          // Sized by the size prop instead of a fixed 40px box.
          sizeSmall: { width: 28, height: 28, padding: 6 },
          sizeMedium: { width: 32, height: 32, padding: 6 },
          sizeLarge: { width: 36, height: 36, padding: 6 },
          root: { borderRadius: radius.md },
        },
      },
      MuiButton: {
        styleOverrides: {
          root: ({ ownerState, theme }) => {
            const size = ownerState.size ?? 'medium';
            const variant = ownerState.variant ?? 'text';
            const padding = {
              contained: { large: '0 18px', medium: '0 14px', small: '0 10px' },
              outlined: { large: '0 18px', medium: '0 14px', small: '0 10px' },
              text: { large: '0 12px', medium: '0 10px', small: '0 8px' },
            }[variant as 'contained' | 'outlined' | 'text'] ?? {
              large: '0 12px',
              medium: '0 10px',
              small: '0 8px',
            };

            // Base hovers every contained color to primary.dark, and light error's contrastText is dark red.
            const tone =
              ownerState.color && ownerState.color !== 'inherit'
                ? (theme.palette[ownerState.color] as
                    | { main: string; dark: string }
                    | undefined)
                : undefined;
            const toneMain = tone?.main ?? theme.palette.primary.main;
            const toneDark = tone?.dark ?? theme.palette.primary.dark;

            return {
              borderRadius: radius.md,
              minHeight: { large: 40, medium: 36, small: 30 }[size],
              fontSize: size === 'large' ? 14 : 13,
              padding: padding[size],
              '&:active:not(.Mui-disabled)': { transform: 'scale(0.98)' },
              ...(variant === 'contained' && {
                border: 'none',
                boxShadow: 'none',
                color: theme.palette.getContrastText(toneMain),
                '&:hover': {
                  border: 'none',
                  boxShadow: 'none',
                  backgroundColor: toneDark,
                  color: theme.palette.getContrastText(toneDark),
                },
                '&.Mui-disabled': { border: 'none', boxShadow: 'none' },
              }),
              ...(variant === 'outlined' && {
                borderWidth: 1,
                borderColor: t.border,
                color: t.text,
                backgroundColor: t.surface,
                '&:hover': {
                  borderWidth: 1,
                  borderColor: t.borderStrong,
                  color: t.text,
                  backgroundColor: t.surfaceSubtle,
                },
                '&.Mui-disabled': { borderWidth: 1, borderColor: t.border },
              }),
              ...(variant === 'text' && {
                color:
                  ownerState.color === 'inherit'
                    ? 'inherit'
                    : theme.palette.primary.main,
                '&:hover': {
                  backgroundColor: t.hover,
                  color: theme.palette.primary.main,
                },
              }),
            };
          },
        },
      },
      MuiButtonGroup: {
        styleOverrides: {
          root: { borderRadius: radius.md },
        },
      },
      MuiOutlinedInput: {
        styleOverrides: {
          root: {
            borderRadius: radius.md,
            backgroundColor: t.surface,
            [`& .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
              borderColor: t.border,
            },
            [`&:hover .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
              borderColor: t.borderStrong,
            },
            [`&.Mui-focused .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
            },
            [`&.Mui-disabled .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
            },
            [`&.Mui-error .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 1,
            },
          },
          // Medium inputs at 40px, small at 32px.
          input: {
            [`&:not(.${inputBaseClasses.inputMultiline})`]: {
              padding: '8px 12px',
              height: '1.5em',
            },
          },
          inputSizeSmall: {
            [`&:not(.${inputBaseClasses.inputMultiline})`]: {
              padding: '4px 10px',
              height: '1.5em',
            },
          },
        },
      },
      MuiInputLabel: {
        styleOverrides: {
          root: {
            '&:not(.MuiInputLabel-shrink)': {
              transform: 'translate(12px, 9px) scale(1)',
              '&.MuiInputLabel-sizeSmall': {
                transform: 'translate(10px, 5px) scale(1)',
              },
            },
          },
        },
      },
      MuiPaper: {
        styleOverrides: {
          rounded: { borderRadius: radius.md },
          elevation: { backgroundImage: 'none' },
        },
      },
      MuiCard: {
        styleOverrides: {
          root: { borderRadius: radius.lg, borderColor: t.border },
        },
      },
      MuiPopover: {
        styleOverrides: {
          paper: { borderColor: t.border, boxShadow: floating },
        },
      },
      MuiMenuItem: {
        styleOverrides: {
          root: ({ theme }) => ({
            fontSize: '0.8125rem',
            borderRadius: radius.sm,
            margin: '0 4px',
            [theme.breakpoints.up('sm')]: { minHeight: 34 },
          }),
        },
      },
      MuiDialog: {
        styleOverrides: {
          paper: {
            borderRadius: radius.lg,
            border: `1px solid ${t.border}`,
            boxShadow: floating,
          },
        },
      },
      MuiDialogTitle: {
        styleOverrides: {
          root: { padding: '18px 20px 0' },
        },
      },
      MuiDialogContent: {
        styleOverrides: {
          root: { padding: '12px 20px', paddingTop: '12px !important' },
        },
      },
      MuiDialogActions: {
        styleOverrides: {
          root: { padding: '12px 20px 18px', gap: 8 },
        },
      },
      MuiTabs: {
        styleOverrides: {
          root: {
            minHeight: 40,
            borderBottom: `1px solid ${t.border}`,
            '.MuiButtonBase-root': {
              fontSize: '0.8125rem',
              padding: '10px 12px',
            },
            '.MuiTabs-indicator': { height: 2 },
          },
        },
      },
      MuiTab: {
        styleOverrides: {
          root: {
            minHeight: 40,
            fontWeight: 500,
            color: t.textSecondary,
            [`&.${tabClasses.selected}`]: { color: t.text },
          },
        },
      },
      MuiAlert: {
        styleOverrides: {
          root: ({ theme }) => ({
            ...theme.typography.body2,
            borderRadius: radius.md,
            border: 'none',
          }),
        },
      },
      MuiAccordion: {
        styleOverrides: {
          root: {
            borderColor: t.border,
            borderRadius: radius.md,
            backgroundColor: t.surface,
          },
        },
      },
      MuiTableContainer: {
        styleOverrides: {
          root: { border: `1px solid ${t.border}`, borderRadius: radius.lg },
        },
      },
      MuiTableCell: {
        styleOverrides: {
          root: { borderBottomColor: t.border, fontSize: '0.8125rem' },
          // Nested under the head so it outranks material-react-table's own sx on header cells.
          head: {
            '.MuiTableHead-root &': {
              fontSize: '0.75rem',
              fontWeight: 500,
              color: t.textSecondary,
              backgroundColor: t.surfaceSubtle,
            },
          },
          sizeMedium: { padding: '10px 12px' },
          sizeSmall: { padding: '6px 12px' },
        },
      },
      MuiTableRow: {
        styleOverrides: {
          root: {
            [`&:last-child > .${tableCellClasses.body}`]: { borderBottom: 0 },
            '&.MuiTableRow-hover:hover': { backgroundColor: t.hover },
          },
        },
      },
      MuiDivider: {
        styleOverrides: {
          root: { borderColor: t.border },
        },
      },
      MuiLinearProgress: {
        styleOverrides: {
          root: {
            height: 6,
            borderWidth: 0,
            borderRadius: 999,
            backgroundColor: t.surfaceSubtle,
          },
          bar: { borderRadius: 999 },
        },
      },
    },
  };

  return mergeThemeOptions(pmmThemeOptions(mode), refresh);
};

export default pmmRefreshThemeOptions;
