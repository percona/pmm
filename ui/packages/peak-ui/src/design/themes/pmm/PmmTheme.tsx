import { PaletteMode, ThemeOptions, createTheme } from '@mui/material';
import { mergeThemeOptions } from '../../merge-theme-options';

import { iconButtonClasses } from '@mui/material/IconButton';
import { inputBaseClasses } from '@mui/material/InputBase';
import { listItemIconClasses } from '@mui/material/ListItemIcon';
import { listItemButtonClasses } from '@mui/material/ListItemButton';
import baseThemeOptions, {
  primitives,
  semanticTokensLight,
  semanticTokensDark,
} from '../base';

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

// PMM semantic color tokens
const pmmTokensLight = { ...semanticTokensLight };
const pmmTokensDark = { ...semanticTokensDark };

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

const pmmThemeOptions = (mode: PaletteMode): ThemeOptions => {
  const tokens = mode === 'light' ? pmmTokensLight : pmmTokensDark;
  const primary = mode === 'light' ? pmmPrimaryLight : pmmPrimaryDark;

  const newOptions: ThemeOptions = {
    palette: {
      mode,
      surfaces: tokens.surfaces,
      primary,
    },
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
        }),
      },
      MuiInputBase: {
        styleOverrides: {
          root: ({ theme }) => ({
            fontSize: theme.typography.inputText.fontSize,
            lineHeight: theme.typography.inputText.lineHeight,
          }),
        },
      },
      MuiButton: {
        styleOverrides: {
          root: ({ ownerState }) => {
            const size = ownerState.size ?? 'medium';
            const sidePadding =
              ownerState.variant === 'contained' ||
              ownerState.variant === 'outlined'
                ? { large: 18, medium: 14, small: 10 }
                : { large: 12, medium: 10, small: 8 };
            return {
              minHeight: { large: 40, medium: 36, small: 30 }[size],
              padding: `4px ${sidePadding[size]}px`,
              // Large keeps its 16px line at 14px text; medium and small stay on 14px lines.
              ...(size === 'large'
                ? { fontSize: 14, lineHeight: 1.1429 }
                : { fontSize: 13 }),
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
      // Medium fields are 40px high and small ones 32px, around a 21px text line.
      MuiOutlinedInput: {
        styleOverrides: {
          root: ({ ownerState }) =>
            ownerState.multiline
              ? {
                  padding:
                    ownerState.size === 'small' ? '5.5px 12px' : '9.5px 12px',
                }
              : {},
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
        },
      },
      MuiMenuItem: {
        styleOverrides: {
          root: ({ theme, ownerState }) => ({
            fontSize: theme.typography.body2.fontSize,
            lineHeight: theme.typography.body2.lineHeight,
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
            },
          },
        },
      },
      MuiAlert: {
        styleOverrides: {
          root: ({ theme }) => ({ ...theme.typography.body2 }),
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
            height: 10,
            borderStyle: 'solid',
            borderRadius: theme.shape.borderRadiusSm,
            borderColor: theme.palette.divider,
            backgroundColor: theme.palette.background.default,
          }),
          bar: ({ theme }) => ({
            borderRadius: theme.shape.borderRadiusSm,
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

  return mergeThemeOptions(baseThemeOptions(mode), newOptions);
};

export default pmmThemeOptions;
