import { PaletteMode, ThemeOptions, createTheme } from '@mui/material';
import { mergeThemeOptions } from '../../merge-theme-options';

import { iconButtonClasses } from '@mui/material/IconButton';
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
          // Large keeps its 16px line at 14px text; medium and small stay on 14px lines.
          root: ({ ownerState }) =>
            ownerState.size === 'large'
              ? { fontSize: 14, lineHeight: 1.1429 }
              : { fontSize: 13 },
        },
      },
      MuiMenuItem: {
        styleOverrides: {
          root: ({ theme }) => ({
            fontSize: theme.typography.body2.fontSize,
            lineHeight: theme.typography.body2.lineHeight,
          }),
        },
      },
      MuiTabs: {
        styleOverrides: {
          root: {
            '.MuiButtonBase-root': {
              fontSize: '0.8125rem',
              lineHeight: '1.2308',
            },
          },
        },
      },
      MuiTab: {
        styleOverrides: {
          root: { fontWeight: 500 },
        },
      },
      MuiTableCell: {
        styleOverrides: {
          root: ({ theme }) => ({
            fontSize: theme.typography.body2.fontSize,
          }),
          // Nested under the body so it outranks the peak-ui Table's body1 on its cells.
          body: ({ theme }) => ({
            '.MuiTableBody-root &': {
              fontSize: theme.typography.body2.fontSize,
              lineHeight: theme.typography.body2.lineHeight,
            },
          }),
          // Nested under the head so it outranks material-react-table's own sx on header cells.
          head: {
            '.MuiTableHead-root &': {
              fontSize: '0.75rem',
              fontWeight: 500,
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
            paddingBottom: 0,
          },
        },
      },
      MuiDialogActions: {
        styleOverrides: {
          root: {
            paddingTop: 0,
          },
        },
      },
    },
  };

  return mergeThemeOptions(baseThemeOptions(mode), newOptions);
};

export default pmmThemeOptions;
