import {
  alpha,
  createTheme,
  type ComponentsOverrides,
  type CSSObject,
  type PaletteMode,
  type Theme,
  type ThemeOptions,
} from '@mui/material/styles';
import type { ButtonProps } from '@mui/material/Button';
import { DatePickerToolbarClassKey } from '@mui/x-date-pickers/DatePicker';
import { MultiSectionDigitalClockClassKey } from '@mui/x-date-pickers';
import { inputBaseClasses } from '@mui/material/InputBase';
import { outlinedInputClasses } from '@mui/material/OutlinedInput';
import { listSubheaderClasses } from '@mui/material/ListSubheader';
import { chartsTooltipClasses } from '@mui/x-charts/ChartsTooltip';
import type {} from '@mui/x-charts/themeAugmentation';
import { CHART_SERIES_COLORS } from '../../chart-colors';

/** The seven categorical series colors charts read as `theme.palette.charts`. */
export interface ChartPalette {
  /** First series color. */
  chart1: string;
  /** Second series color. */
  chart2: string;
  /** Third series color. */
  chart3: string;
  /** Fourth series color. */
  chart4: string;
  /** Fifth series color. */
  chart5: string;
  /** Sixth series color. */
  chart6: string;
  /** Seventh series color. */
  chart7: string;
}

declare module '@mui/material/styles' {
  interface PaletteOptions {
    neutral?: SimplePaletteColorOptions;
    surfaces?: {
      default?: string;
      backdrop?: string;
      high?: string;
      low?: string;
    };
    dividers?: {
      divider?: string;
      dividerStrong?: string;
      dividerStronger?: string;
      contour?: string;
    };
    charts?: Partial<ChartPalette>;
  }

  interface Palette extends PaletteOptions {
    dividers: {
      divider: string;
      dividerStrong: string;
      dividerStronger: string;
      contour: string;
    };
    charts: ChartPalette;
  }

  interface SimplePaletteColorOptions {
    surface?: string;
    hover?: string;
    selected?: string;
    focus?: string;
    focusVisible?: string;
    outlinedBorder?: string;
  }

  interface PaletteColor {
    surface?: string;
    hover?: string;
    selected?: string;
    focus?: string;
    focusVisible?: string;
    outlinedBorder?: string;
  }

  interface TypeAction {
    focusVisible: string;
    focusVisibleOpacity: number;
    outlinedBorder: string;
    outlinedBorderOpacity: number;
  }

  interface TypographyVariants {
    code: React.CSSProperties;
    sectionHeading: React.CSSProperties;
    subHead1: React.CSSProperties;
    subHead2: React.CSSProperties;
    helperText: React.CSSProperties;
    menuText: React.CSSProperties;
    inputText: React.CSSProperties;
    inputLabel: React.CSSProperties;
  }

  interface TypographyVariantsOptions {
    code?: React.CSSProperties;
    sectionHeading: React.CSSProperties;
    subHead1: React.CSSProperties;
    subHead2: React.CSSProperties;
    helperText: React.CSSProperties;
    menuText: React.CSSProperties;
    inputText: React.CSSProperties;
    inputLabel: React.CSSProperties;
  }

  interface ComponentNameToClassKey {
    MuiDateCalendar: DatePickerToolbarClassKey;
    MuiMultiSectionDigitalClock: MultiSectionDigitalClockClassKey;
  }

  interface Components<Theme = unknown> {
    MuiDateCalendar?: {
      styleOverrides?: ComponentsOverrides<Theme>['MuiDateCalendar'];
    };
    MuiMultiSectionDigitalClock?: {
      styleOverrides?: ComponentsOverrides<Theme>['MuiMultiSectionDigitalClock'];
    };
  }

  interface Shape {
    borderRadiusXs: number;
    borderRadiusSm: number;
    borderRadiusMd: number;
    borderRadiusLg: number;
    borderRadiusXl: number;
    borderRadiusFull: number;
  }

  interface ShapeOptions {
    borderRadiusXs?: number;
    borderRadiusSm?: number;
    borderRadiusMd?: number;
    borderRadiusLg?: number;
    borderRadiusXl?: number;
    borderRadiusFull?: number;
  }
}

declare module '@mui/material/Typography' {
  interface TypographyPropsVariantOverrides {
    code: true;
    sectionHeading: true;
    subHead1: true;
    subHead2: true;
    helperText: true;
    menuText: true;
    inputText: true;
    inputLabel: true;
  }
}

declare module '@mui/material/Alert' {
  interface AlertPropsColorOverrides {
    neutral: true;
  }
}

declare module '@mui/material/Paper' {
  interface PaperPropsVariantOverrides {
    grey: true;
    dashed: true;
  }
}

const fontDisplay =
  "'Poppins', -apple-system, BlinkMacSystemFont, 'Segoe UI', 'Helvetica Neue', Arial, sans-serif";

const fontMonospace =
  '"Roboto Mono", ui-monospace, "SF Mono", "SFMono-Regular", Menlo, Monaco, Consolas, "Cascadia Mono", "DejaVu Sans Mono", "Liberation Mono", monospace';

// Shared code typography identity. Consumers own font-size and line-height (context-dependent).
const codeTypography: React.CSSProperties = {
  fontFamily: fontMonospace,
  fontWeight: 450,
  letterSpacing: 0,
};

// Color Primitives — Shared across all themes (Figma: primary / tech / extra / pure)
export const primitives = {
  primary: {
    purple: {
      950: '#1F0D68',
      900: '#381999',
      800: '#421CBB',
      700: '#5022DF',
      600: '#653DF4',
      500: '#7056FC',
      400: '#9387FE',
      300: '#B6B2FF',
      200: '#D6D5FF',
      100: '#EAE8FF',
      50: '#F3F3FF',
    },
    yellow: {
      950: '#2E3003',
      900: '#5A5F02',
      800: '#7D8301',
      700: '#9FA701',
      600: '#B8C200',
      500: '#D4DB00',
      400: '#E8F000',
      300: '#F6FE54',
      200: '#F9FDA5',
      100: '#FBFDD3',
      50: '#FCFDE7',
    },
    black: {
      950: '#282727',
      900: '#3D3C3C',
      800: '#464444',
      700: '#504E4F',
      600: '#5E5C5D',
      500: '#6F6B6B',
      400: '#8A8686',
      300: '#B1AFB0',
      200: '#D1D0D0',
      100: '#E7E6E6',
      50: '#F6F5F5',
    },
  },
  tech: {
    mysql: {
      950: '#411409',
      900: '#782E16',
      800: '#953517',
      700: '#BB4213',
      600: '#E65A15',
      500: '#F0721F',
      400: '#F49143',
      300: '#F8B879',
      200: '#FBD6AD',
      100: '#FDEDD7',
      50: '#FEF7EE',
    },
    redis: {
      950: '#43100C',
      900: '#7C2620',
      800: '#95271F',
      700: '#B42B21',
      600: '#D6362A',
      500: '#EA5449',
      400: '#F47E75',
      300: '#F9AEA8',
      200: '#FCCFCC',
      100: '#FDE5E3',
      50: '#FEF3F2',
    },
    mongodb: {
      950: '#072C10',
      900: '#175025',
      800: '#1A6129',
      700: '#1B7A2F',
      600: '#1FA23A',
      500: '#2BBC48',
      400: '#52D66D',
      300: '#8CE99F',
      200: '#BEF4C8',
      100: '#DEFAE3',
      50: '#F1FCF2',
    },
    postgresql: {
      950: '#0A3161',
      900: '#084AA0',
      800: '#005ED6',
      700: '#0073FF',
      600: '#2486FF',
      500: '#479DFF',
      400: '#6BB0FF',
      300: '#8FC5FF',
      200: '#ADD5FF',
      100: '#CCE5FF',
      50: '#EBF5FF',
    },
    valkey: {
      950: '#420566',
      900: '#601A89',
      800: '#751EAB',
      700: '#8B1FD1',
      600: '#A83FEF',
      500: '#B452FA',
      400: '#C982FE',
      300: '#DDB3FF',
      200: '#ECD4FF',
      100: '#F5E8FF',
      50: '#FBF5FF',
    },
    kubernetes: {
      950: '#0D2E44',
      900: '#144866',
      800: '#12567A',
      700: '#106494',
      600: '#127EB7',
      500: '#2AA6DF',
      400: '#48B6E8',
      300: '#88CFF1',
      200: '#C0E4F7',
      100: '#E3F1FB',
      50: '#F1F9FE',
    },
  },
  extra: {
    gold: {
      950: '#150F04',
      900: '#493408',
      800: '#7D5A08',
      700: '#AC8006',
      600: '#D7A604',
      500: '#FCCA03',
      400: '#FED520',
      300: '#FFDF3D',
      200: '#FFE866',
      100: '#FFF199',
      50: '#FFFBE0',
    },
  },
  pure: {
    black: '#000000',
    white: '#FFFFFF',
  },
} as const;

export type Primitives = typeof primitives;

// Semantic color tokens - Light mode
export const semanticTokensLight = {
  // Structural UI (light mode)
  surfaces: {
    elevation0: primitives.primary.black[50],
    elevation1: primitives.pure.white,
    backdrop: 'rgba(0, 0, 0, 0.7)',
  },
  text: {
    primary: 'rgb(40, 39, 39)',
    secondary: 'rgba(40, 39, 39, 0.55)',
    disabled: 'rgba(40, 39, 39, 0.41)',
    accent1: primitives.tech.kubernetes[600],
    accent2: primitives.primary.purple[500],
    accent3: primitives.primary.yellow[800],
  },
  lines: {
    contour: 'rgba(0, 0, 0, 0.08)',
    divider: 'rgba(40, 39, 39, 0.25)',
    dividerStrong: 'rgba(40, 39, 39, 0.5)',
    dividerStronger: 'rgb(40, 39, 39)',
  },
  action: {
    active: 'rgb(40, 39, 39)',
    hover: 'rgba(40, 39, 39, 0.04)',
    hoverOpacity: 0.04,
    selected: 'rgba(40, 39, 39, 0.08)',
    selectedOpacity: 0.08,
    disabled: 'rgba(40, 39, 39, 0.12)',
    disabledOpacity: 0.12,
    focus: 'rgba(40, 39, 39, 0.12)',
    focusOpacity: 0.12,
  },
  // Semantic (light mode)
  success: {
    dark: primitives.tech.mongodb[900],
    main: primitives.tech.mongodb[700],
    light: primitives.tech.mongodb[500],
    contrastText: primitives.tech.mongodb[900],
    surface: primitives.tech.mongodb[50],
  },
  informative: {
    dark: primitives.tech.kubernetes[900],
    main: primitives.tech.kubernetes[700],
    light: primitives.tech.kubernetes[500],
    contrastText: primitives.tech.kubernetes[900],
    surface: primitives.tech.kubernetes[50],
  },
  warning: {
    dark: primitives.extra.gold[800],
    main: primitives.extra.gold[600],
    light: primitives.extra.gold[400],
    contrastText: primitives.extra.gold[800],
    surface: primitives.extra.gold[50],
  },
  error: {
    dark: primitives.tech.redis[900],
    main: primitives.tech.redis[700],
    light: primitives.tech.redis[500],
    contrastText: primitives.tech.redis[900],
    surface: primitives.tech.redis[50],
  },
  neutral: {
    dark: primitives.primary.black[950],
    main: primitives.primary.black[700],
    light: primitives.primary.black[400],
    contrastText: primitives.primary.black[950],
    surface: 'rgba(40, 39, 39, 0.12)',
  },
  // Charts (light mode)
  charts: {
    chart1: primitives.primary.purple[400],
    chart2: primitives.primary.yellow[400],
    chart3: primitives.tech.postgresql[500],
    chart4: primitives.tech.mysql[400],
    chart5: primitives.tech.mongodb[400],
    chart6: primitives.tech.redis[500],
    chart7: primitives.primary.black[300],
  },
};

// Semantic color tokens — Dark mode
export const semanticTokensDark = {
  // Structural UI (dark mode)
  surfaces: {
    elevation0: primitives.primary.black[900],
    elevation1: primitives.primary.black[950],
    backdrop: 'rgba(0, 0, 0, 0.7)',
  },
  text: {
    primary: 'rgb(246, 245, 245)',
    secondary: 'rgba(246, 245, 245, 0.71)',
    disabled: 'rgba(246, 245, 245, 0.56)',
    accent1: primitives.tech.kubernetes[300],
    accent2: primitives.primary.purple[300],
    accent3: primitives.primary.yellow[200],
  },
  lines: {
    contour: 'rgba(255, 255, 255, 0.12)',
    divider: 'rgba(255, 255, 255, 0.25)',
    dividerStrong: 'rgba(255, 255, 255, 0.5)',
    dividerStronger: 'rgb(255, 255, 255)',
  },
  action: {
    active: 'rgb(246, 245, 245)',
    hover: 'rgba(246, 245, 245, 0.08)',
    hoverOpacity: 0.08,
    selected: 'rgba(246, 245, 245, 0.16)',
    selectedOpacity: 0.16,
    disabled: 'rgba(246, 245, 245, 0.15)',
    disabledOpacity: 0.15,
    focus: 'rgba(246, 245, 245, 0.15)',
    focusOpacity: 0.15,
  },
  // Semantic (dark mode)
  success: {
    dark: primitives.tech.mongodb[800],
    main: primitives.tech.mongodb[600],
    light: primitives.tech.mongodb[400],
    contrastText: primitives.pure.white,
    surface: primitives.tech.mongodb[800],
  },
  informative: {
    dark: primitives.tech.kubernetes[700],
    main: primitives.tech.kubernetes[500],
    light: primitives.tech.kubernetes[300],
    contrastText: primitives.pure.white,
    surface: primitives.tech.kubernetes[700],
  },
  warning: {
    dark: primitives.extra.gold[600],
    main: primitives.extra.gold[400],
    light: primitives.extra.gold[200],
    contrastText: primitives.extra.gold[900],
    surface: primitives.extra.gold[100],
  },
  error: {
    dark: primitives.tech.redis[700],
    main: primitives.tech.redis[500],
    light: primitives.tech.redis[300],
    contrastText: primitives.pure.white,
    surface: primitives.tech.redis[700],
  },
  neutral: {
    dark: primitives.primary.black[600],
    main: primitives.primary.black[400],
    light: primitives.primary.black[200],
    contrastText: primitives.primary.black[50],
    surface: 'rgba(246, 245, 245, 0.15)',
  },
  // Charts (dark mode)
  charts: {
    chart1: primitives.primary.purple[400],
    chart2: primitives.primary.yellow[300],
    chart3: primitives.tech.postgresql[400],
    chart4: primitives.tech.mysql[300],
    chart5: primitives.tech.mongodb[300],
    chart6: primitives.tech.redis[400],
    chart7: primitives.primary.black[300],
  },
};

// Primary color tokens
export const defaultPrimaryLight = {
  dark: primitives.primary.black[950],
  main: primitives.primary.black[900],
  light: primitives.primary.black[800],
  contrastText: primitives.pure.white,
  hover: 'rgba(40, 39, 39, 0.04)',
  selected: 'rgba(40, 39, 39, 0.08)',
  focus: 'rgba(40, 39, 39, 0.12)',
  focusVisible: 'rgba(40, 39, 39, 0.3)',
  outlinedBorder: 'rgba(40, 39, 39, 0.5)',
};
export const defaultPrimaryDark = {
  dark: primitives.primary.black[50],
  main: primitives.pure.white,
  light: primitives.pure.white,
  contrastText: primitives.primary.black[950],
  hover: 'rgba(255, 255, 255, 0.08)',
  selected: 'rgba(255, 255, 255, 0.12)',
  focus: 'rgba(255, 255, 255, 0.15)',
  focusVisible: 'rgba(255, 255, 255, 0.3)',
  outlinedBorder: 'rgba(255, 255, 255, 0.5)',
};

export type SemanticTokens = typeof semanticTokensLight;
export type PrimaryTokens = typeof defaultPrimaryLight;

// Border radius scale shared across all themes. borderRadiusSm is the theme-wide default.
export const shape = {
  borderRadiusXs: 3,
  borderRadiusSm: 5,
  borderRadiusMd: 8,
  borderRadiusLg: 13,
  borderRadiusXl: 21,
  borderRadiusFull: 999,
} as const;

export type ShapeTokens = typeof shape;

const BaseTheme = createTheme();

// A region to point out, such as an empty state: a 2px dashed outline, 6px dashes 4px apart. It is drawn,
// because a CSS dashed border spaces its dashes however the browser likes; half the 4px stroke is clipped.
const dashedOutline = (color: string, radius: number) =>
  `url("data:image/svg+xml,${encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%"><rect width="100%" height="100%" fill="none" rx="${radius}" ry="${radius}" stroke="${color}" stroke-width="4" stroke-dasharray="6 4"/></svg>`
  )}")`;

// Figma shadow/elevation2 & elevation4
const BUTTON_ELEVATION_2 =
  '0px 0px 1px 0px rgba(0,0,0,0.24), 0px 2px 2px 0px rgba(0,0,0,0.2), 0px 2px 4px 0px rgba(0,0,0,0.24)';
const BUTTON_ELEVATION_4 =
  '0px 0px 1px 0px rgba(0,0,0,0.2), 0px 4px 2px 0px rgba(0,0,0,0.16), 0px 4px 8px 0px rgba(0,0,0,0.22)';
// Figma shadow/elevation8
const MENU_ELEVATION_8 =
  '0px 0px 1px 0px rgba(0,0,0,0.16), 0px 8px 4px 0px rgba(0,0,0,0.12), 0px 8px 16px 0px rgba(0,0,0,0.2)';

// The Figma List and Menu row states take the primary tokens, so each theme tints them its own way: neutral in Base, purple in PMM.
const rowStateStyles = (theme: Theme): CSSObject => ({
  '&:hover': {
    backgroundColor: theme.palette.primary.hover,
    '@media (hover: none)': {
      backgroundColor: 'transparent',
    },
  },
  '&.Mui-focusVisible': {
    backgroundColor: theme.palette.primary.focus,
  },
  '&.Mui-selected': {
    backgroundColor: theme.palette.primary.selected,
    // MUI's own selected hover and focus rules outrank the two above, so a selected row pins them.
    '&:hover, &.Mui-focusVisible': {
      backgroundColor: theme.palette.primary.selected,
    },
  },
});

const buttonVariantStyles = (
  variant: string,
  theme: Theme,
  color: ButtonProps['color'] = 'primary'
): CSSObject => {
  // Only primary has its own state tokens; MUI tints the other colors' hover from their palette entry.
  const tone =
    color === 'primary' || color === 'inherit'
      ? undefined
      : theme.palette[color];
  const focusVisible = tone
    ? alpha(tone.main, 0.3)
    : theme.palette.primary.focusVisible;
  switch (variant) {
    case 'contained':
      return {
        border: '2px solid transparent',
        boxShadow: BUTTON_ELEVATION_2,
        '&:hover': {
          backgroundColor: (tone ?? theme.palette.primary).dark,
          ...(tone && { color: theme.palette.getContrastText(tone.dark) }),
          border: '2px solid transparent',
          boxShadow: BUTTON_ELEVATION_4,
        },
        '&.Mui-disabled': {
          backgroundColor: theme.palette.action.disabled,
          color: theme.palette.text.disabled,
          border: '2px solid transparent',
          boxShadow: 'none',
        },
      };
    case 'outlined':
      return {
        borderWidth: 2,
        borderStyle: 'solid',
        borderColor: (tone ?? theme.palette.primary).main,
        '&:hover': {
          borderWidth: 2,
          ...(!tone && {
            backgroundColor: theme.palette.primary.hover,
            borderColor: theme.palette.primary.light,
            color: theme.palette.primary.light,
          }),
        },
        // Ripples are off, so keyboard focus needs a look of its own.
        '&.Mui-focusVisible': {
          backgroundColor: focusVisible,
        },
        '&.Mui-disabled': {
          borderWidth: 2,
          color: theme.palette.text.disabled,
        },
      };
    default:
      return {
        border: 'none',
        ...(!tone && {
          '&:hover': {
            backgroundColor: theme.palette.primary.hover,
            color: theme.palette.primary.light,
          },
        }),
        '&.Mui-focusVisible': {
          backgroundColor: focusVisible,
        },
        '&.Mui-disabled': {
          color: theme.palette.text.disabled,
        },
      };
  }
};

const invertedTokens = (theme: Theme) =>
  theme.palette.mode === 'light' ? semanticTokensDark : semanticTokensLight;

const baseThemeOptions = (mode: PaletteMode): ThemeOptions => {
  const tokens = mode === 'light' ? semanticTokensLight : semanticTokensDark;
  const primary = mode === 'light' ? defaultPrimaryLight : defaultPrimaryDark;

  return {
    palette: {
      mode,
      // Primary colors tokens (Default for Base - other themes can override this)
      primary: {
        main: primary.main,
        dark: primary.dark,
        light: primary.light,
        contrastText: primary.contrastText,
        hover: primary.hover,
        selected: primary.selected,
        focus: primary.focus,
        focusVisible: primary.focusVisible,
        outlinedBorder: primary.outlinedBorder,
      },
      // Text colors
      text: {
        primary: tokens.text.primary,
        secondary: tokens.text.secondary,
        disabled: tokens.text.disabled,
      },
      // Messaging colors tokens
      error: {
        main: tokens.error.main,
        light: tokens.error.light,
        dark: tokens.error.dark,
        contrastText: tokens.error.contrastText,
        surface: tokens.error.surface,
      },
      warning: {
        main: tokens.warning.main,
        light: tokens.warning.light,
        dark: tokens.warning.dark,
        contrastText: tokens.warning.contrastText,
        surface: tokens.warning.surface,
      },
      info: {
        main: tokens.informative.main,
        light: tokens.informative.light,
        dark: tokens.informative.dark,
        contrastText: tokens.informative.contrastText,
        surface: tokens.informative.surface,
      },
      success: {
        main: tokens.success.main,
        light: tokens.success.light,
        dark: tokens.success.dark,
        contrastText: tokens.success.contrastText,
        surface: tokens.success.surface,
      },
      neutral: {
        main: tokens.neutral.main,
        light: tokens.neutral.light,
        dark: tokens.neutral.dark,
        contrastText: tokens.neutral.contrastText,
        surface: tokens.neutral.surface,
      },
      // Action colors
      action: {
        active: tokens.action.active,
        hover: tokens.action.hover,
        hoverOpacity: tokens.action.hoverOpacity,
        selected: tokens.action.selected,
        selectedOpacity: tokens.action.selectedOpacity,
        disabled: tokens.action.disabled,
        disabledOpacity: tokens.action.disabledOpacity,
        focus: tokens.action.focus,
        focusOpacity: tokens.action.focusOpacity,
      },
      // Background/Surfaces
      background: {
        default: tokens.surfaces.elevation0,
        paper: tokens.surfaces.elevation1,
      },
      surfaces: {
        backdrop: tokens.surfaces.backdrop,
        low: tokens.surfaces.elevation0,
        high: tokens.surfaces.elevation1,
      },
      // Other color tokens
      divider: tokens.lines.divider,
      dividers: {
        divider: tokens.lines.divider,
        dividerStrong: tokens.lines.dividerStrong,
        dividerStronger: tokens.lines.dividerStronger,
        contour: tokens.lines.contour,
      },
      charts: tokens.charts,
    },
    typography: {
      code: codeTypography,
      h1: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        [BaseTheme.breakpoints.down('sm')]: {
          fontSize: '2rem',
          letterSpacing: '-0.04rem',
        },
        [BaseTheme.breakpoints.up('sm')]: {
          fontSize: '3rem',
          letterSpacing: '-0.06rem',
        },
        lineHeight: '1.0625',
      },
      h2: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        [BaseTheme.breakpoints.down('sm')]: {
          fontSize: '1.8125rem',
          lineHeight: '1.069',
          letterSpacing: '-0.01813rem',
        },
        [BaseTheme.breakpoints.up('sm')]: {
          fontSize: '2.5rem',
          lineHeight: '1.075',
          letterSpacing: '-0.025rem',
        },
      },
      h3: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        [BaseTheme.breakpoints.down('sm')]: {
          fontSize: '1.625rem',
          lineHeight: '1.077',
        },
        [BaseTheme.breakpoints.up('sm')]: {
          fontSize: '2.0625rem',
          lineHeight: '1.0607',
        },
      },
      h4: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        [BaseTheme.breakpoints.down('sm')]: {
          fontSize: '1.4375rem',
          lineHeight: '1.0435',
        },
        [BaseTheme.breakpoints.up('sm')]: {
          fontSize: '1.75rem',
          lineHeight: '1.0715',
        },
      },
      h5: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        [BaseTheme.breakpoints.down('sm')]: {
          fontSize: '1.25rem',
          lineHeight: '1.15',
        },
        [BaseTheme.breakpoints.up('sm')]: {
          fontSize: '1.4375rem',
          lineHeight: '1.1305',
        },
      },
      h6: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        [BaseTheme.breakpoints.down('sm')]: {
          fontSize: '1.125rem',
          lineHeight: '1.2778',
        },
        [BaseTheme.breakpoints.up('sm')]: {
          fontSize: '1.1875rem',
          lineHeight: '1.2632',
        },
      },
      // MUI's own subtitle2, kept at its size with a 22px line.
      subtitle2: {
        lineHeight: '1.5715',
      },
      subHead1: {
        fontWeight: 500,
        fontSize: '1.1875rem',
        lineHeight: '1.1053',
      },
      subHead2: {
        fontWeight: 500,
        fontSize: '1rem',
        lineHeight: '1.25',
      },
      overline: {
        fontFamily: fontDisplay,
        fontWeight: 700,
        fontSize: '0.6875rem',
        lineHeight: '1.091',
        letterSpacing: '0.125em',
        textTransform: 'uppercase',
      },
      // Figma titling/section-heading
      sectionHeading: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        fontSize: '1rem',
        lineHeight: '1.25',
        letterSpacing: 0,
      },
      body1: {
        fontWeight: 400,
        fontSize: '1rem',
        lineHeight: '1.375',
      },
      body2: {
        fontWeight: 400,
        fontSize: '0.875rem',
        lineHeight: '1.5',
      },
      caption: {
        fontWeight: 400,
        fontSize: '0.8125rem',
        lineHeight: '1.3847',
      },
      button: {
        fontWeight: 600,
        fontFamily: fontDisplay,
        fontSize: '0.9375rem',
        lineHeight: '1.0667',
        textTransform: 'none',
      },
      menuText: {
        fontFamily: fontDisplay,
        fontWeight: 600,
        fontSize: '0.875rem',
        lineHeight: '1.2858',
      },
      inputText: {
        fontWeight: 400,
        fontSize: '1rem',
        lineHeight: '1.5',
      },
      inputLabel: {
        fontWeight: 500,
        fontSize: '0.75rem',
        lineHeight: '1',
        letterSpacing: '0.0075rem',
      },
      helperText: {
        fontWeight: 450,
        fontSize: '0.75rem',
        lineHeight: '1.25',
        letterSpacing: '0.0075rem',
      },
    },
    shadows: [
      'none',
      '0px 2px 1px -1px rgba(0, 0, 0, 0.2), 0px 1px 1px 0px rgba(0, 0, 0, 0.14), 0px 1px 3px 0px rgba(0, 0, 0, 0.12)',
      '0px 3px 1px -2px rgba(0, 0, 0, 0.2), 0px 2px 2px rgba(0, 0, 0, 0.14), 0px 1px 5px rgba(0, 0, 0, 0.12)',
      '0px 3px 3px -2px rgba(0, 0, 0, 0.2), 0px 3px 4px 0px rgba(0, 0, 0, 0.14), 0px 1px 8px 0px rgba(0, 0, 0, 0.12)',
      '0px 2px 4px -1px rgba(0, 0, 0, 0.2), 0px 4px 5px rgba(0, 0, 0, 0.14), 0px 1px 10px rgba(0, 0, 0, 0.12)',
      '0px 3px 5px -1px rgba(0, 0, 0, 0.2), 0px 5px 8px 0px rgba(0, 0, 0, 0.14), 0px 1px 14px 0px rgba(0, 0, 0, 0.12)',
      '0px 3px 5px -1px rgba(0, 0, 0, 0.2), 0px 6px 10px 0px rgba(0, 0, 0, 0.14), 0px 1px 18px 0px rgba(0, 0, 0, 0.12)',
      '0px 4px 5px -2px rgba(0, 0, 0, 0.2), 0px 7px 10px 1px rgba(0, 0, 0, 0.14), 0px 2px 16px 1px rgba(0, 0, 0, 0.12)',
      '0px 5px 5px -3px rgba(0, 0, 0, 0.2), 0px 8px 10px 1px rgba(0, 0, 0, 0.14), 0px 3px 14px 2px rgba(0, 0, 0, 0.12)',
      '0px 5px 6px -3px rgba(0, 0, 0, 0.2), 0px 9px 12px 1px rgba(0, 0, 0, 0.14), 0px 3px 16px 2px rgba(0, 0, 0, 0.12)',
      '0px 6px 6px -3px rgba(0, 0, 0, 0.2), 0px 10px 14px 1px rgba(0, 0, 0, 0.14), 0px 4px 18px 3px rgba(0, 0, 0, 0.12)',
      '0px 6px 7px -4px rgba(0, 0, 0, 0.2), 0px 11px 15px 1px rgba(0, 0, 0, 0.14), 0px 4px 20px 3px rgba(0, 0, 0, 0.12)',
      '0px 7px 8px -4px rgba(0, 0, 0, 0.2), 0px 12px 17px 2px rgba(0, 0, 0, 0.14), 0px 5px 22px 4px rgba(0, 0, 0, 0.12)',
      '0px 7px 8px -4px rgba(0, 0, 0, 0.2), 0px 13px 19px 2px rgba(0, 0, 0, 0.14), 0px 5px 24px 4px rgba(0, 0, 0, 0.12)',
      '0px 7px 9px -4px rgba(0, 0, 0, 0.2), 0px 14px 21px 2px rgba(0, 0, 0, 0.14), 0px 5px 26px 4px rgba(0, 0, 0, 0.12)',
      '0px 8px 9px -5px rgba(0, 0, 0, 0.2), 0px 15px 22px 2px rgba(0, 0, 0, 0.14), 0px 6px 28px 5px rgba(0, 0, 0, 0.12)',
      '0px 8px 10px -5px rgba(0, 0, 0, 0.2), 0px 16px 24px 2px rgba(0, 0, 0, 0.14), 0px 6px 30px 5px rgba(0, 0, 0, 0.12)',
      '0px 8px 11px -5px rgba(0, 0, 0, 0.2), 0px 17px 26px 2px rgba(0, 0, 0, 0.14), 0px 6px 32px 5px rgba(0, 0, 0, 0.12)',
      '0px 9px 11px -5px rgba(0, 0, 0, 0.2), 0px 18px 28px 2px rgba(0, 0, 0, 0.14), 0px 7px 34px 6px rgba(0, 0, 0, 0.12)',
      '0px 9px 12px -6px rgba(0, 0, 0, 0.2), 0px 19px 29px 2px rgba(0, 0, 0, 0.14), 0px 7px 36px 6px rgba(0, 0, 0, 0.12)',
      '0px 10px 13px -6px rgba(0, 0, 0, 0.2), 0px 20px 31px 3px rgba(0, 0, 0, 0.14), 0px 8px 38px 7px rgba(0, 0, 0, 0.12)',
      '0px 10px 13px -6px rgba(0, 0, 0, 0.2), 0px 21px 33px 3px rgba(0, 0, 0, 0.14), 0px 8px 40px 7px rgba(0, 0, 0, 0.12)',
      '0px 10px 14px -6px rgba(0, 0, 0, 0.2), 0px 22px 35px 3px rgba(0, 0, 0, 0.14), 0px 8px 42px 7px rgba(0, 0, 0, 0.12)',
      '0px 11px 14px -7px rgba(0, 0, 0, 0.2), 0px 23px 36px 3px rgba(0, 0, 0, 0.14), 0px 9px 44px 8px rgba(0, 0, 0, 0.12)',
      '0px 11px 15px -7px rgba(0, 0, 0, 0.2), 0px 24px 38px 3px rgba(0, 0, 0, 0.14), 0px 9px 46px 8px rgba(0, 0, 0, 0.12)',
    ],
    breakpoints: {
      values: {
        xs: 0,
        sm: 600,
        md: 900,
        lg: 1200,
        xl: 1536,
      },
    },
    shape: {
      ...shape,
      borderRadius: shape.borderRadiusSm,
    },
    components: {
      MuiCssBaseline: {
        styleOverrides: (theme) => ({
          'code:not(pre code)': {
            ...codeTypography,
            fontSize: '0.875em',
            color: theme.palette.text.secondary,
            backgroundColor: theme.palette.action.hover,
            border: `1px solid ${theme.palette.dividers?.contour}`,
            borderRadius: `${shape.borderRadiusXs}px`,
            padding: '0 0.125em 0.0625em',
            whiteSpace: 'break-spaces' as const,
            wordBreak: 'break-word' as const,
          },
        }),
      },
      MuiInputBase: {
        styleOverrides: {
          root: () => ({
            fontSize: '16px',
            fontWeight: 400,
            maxWidth: '100%',
          }),
        },
      },
      MuiSelect: {
        styleOverrides: {
          select: {
            '& > *': {
              maxWidth: '100%',
              overflow: 'hidden',
              textOverflow: 'ellipsis',
              whiteSpace: 'nowrap',
            },
            [`.${outlinedInputClasses.adornedEnd} &`]: {
              // End adornments reserve their own flex space; only a small gap is needed here
              paddingRight: '8px !important',
            },
            // End adornments flow before the absolutely-positioned caret; the last one clears it
            '& ~ .MuiInputAdornment-positionEnd:last-of-type': {
              marginRight: '26px',
            },
          },
          icon: {
            // outlined only: standard/filled selects (e.g. TablePagination) keep right: 0
            [`.${outlinedInputClasses.root} &`]: {
              right: '12px !important',
            },
          },
        },
      },
      MuiButtonBase: {
        defaultProps: {
          disableRipple: true,
        },
        styleOverrides: {
          root: ({ theme }) => ({
            '&.MuiIconButton-root:not(:focus-visible):focus:not(:hover)': {
              backgroundColor: 'transparent',
            },
            '&.MuiIconButton-root:focus-visible:focus': {
              backgroundColor: theme.palette.primary.focusVisible,
            },
            '&.MuiIconButton-root:focus-visible': {
              backgroundColor: theme.palette.primary.focusVisible,
            },
          }),
        },
      },
      MuiSvgIcon: {
        styleOverrides: {
          fontSizeSmall: { fontSize: 16 },
          fontSizeMedium: { fontSize: 20 },
          fontSizeLarge: { fontSize: 24 },
        },
      },
      MuiIconButton: {
        styleOverrides: {
          root: ({ theme, ownerState }) => ({
            ...((!ownerState.color || ownerState.color === 'default') && {
              color: theme.palette.text.primary,
              '--IconButton-hoverBg': theme.palette.primary.hover,
            }),
            '&.Mui-disabled': {
              color: theme.palette.text.disabled,
            },
          }),
          colorSecondary: ({ theme }) => ({
            color: theme.palette.text.secondary,
            '--IconButton-hoverBg': theme.palette.primary.hover,
          }),
          sizeSmall: {
            width: 40,
            height: 40,
            padding: 12,
            '& > .MuiSvgIcon-root': { width: 16, height: 16 },
          },
          sizeMedium: {
            width: 40,
            height: 40,
            padding: 10,
            '& > .MuiSvgIcon-root': { width: 20, height: 20 },
          },
          sizeLarge: {
            width: 40,
            height: 40,
            padding: 8,
            '& > .MuiSvgIcon-root': { width: 24, height: 24 },
          },
        },
      },
      MuiButton: {
        defaultProps: {
          disableTouchRipple: true,
        },
        styleOverrides: {
          root: ({ ownerState, theme }) => {
            const size = ownerState.size ?? 'medium';
            const variant = ownerState.variant ?? 'text';

            // Contained/outlined: 12px layout slot; icon overflows toward the edge.
            // Sizes match Icon Button / Peak library (24 / 20 / 16). Text: no edge pull.
            const iconSlot = 12;
            const iconSize =
              size === 'large' ? 24 : size === 'medium' ? 20 : 16;
            const iconEdgePull = variant === 'text' ? 0 : iconSize - iconSlot;

            const paddingByVariant = {
              contained: {
                large: '4px 24px',
                medium: '5px 18px',
                small: '4px 9px',
              },
              outlined: {
                large: '4px 24px',
                medium: '5px 18px',
                small: '4px 9px',
              },
              text: { large: '0px 8px', medium: '0px 7px', small: '0px 4px' },
            };
            const padding = (paddingByVariant[variant] ??
              paddingByVariant.text)[size];

            const minHeight = { large: 40, medium: 32, small: 24 }[size];
            const fontSize = { large: 15, medium: 13, small: 13 }[size];
            const lineHeight = { large: 1.0667, medium: 1.077, small: 1.077 }[
              size
            ];

            return {
              borderRadius: theme.shape.borderRadiusFull,
              minHeight,
              fontSize,
              padding,
              lineHeight,

              '.MuiButton-startIcon, .MuiButton-endIcon': {
                height: 0,
                alignItems: 'center',
                '& > *:nth-of-type(1)': {
                  fontSize: iconSize,
                  width: iconSize,
                  height: iconSize,
                },
              },
              '.MuiButton-startIcon': {
                marginLeft: iconEdgePull ? -iconEdgePull : 0,
                marginRight: 4,
              },
              '.MuiButton-endIcon': {
                marginLeft: 4,
                marginRight: iconEdgePull ? -iconEdgePull : 0,
              },

              ...buttonVariantStyles(variant, theme, ownerState.color),
            };
          },
        },
      },
      MuiButtonGroup: {
        styleOverrides: {
          root: {
            borderRadius: `${shape.borderRadiusFull}px`,
          },
          grouped: ({ ownerState }) => ({
            '&:not(:last-of-type)': {
              ...(ownerState.variant === 'contained' && {
                borderRight: 0,
              }),
              marginLeft: '-2px',
            },
            '&:not(:first-of-type)': {
              marginLeft: '-2px',
            },
          }),
        },
      },
      // The Figma Menu surface, shared by every popover: menus and selects included.
      MuiPopover: {
        styleOverrides: {
          paper: ({ theme }) => ({
            borderRadius: theme.shape.borderRadiusMd,
            border: `1px solid ${theme.palette.divider}`,
            boxShadow: MENU_ELEVATION_8,
            // Dark mode keeps the elevation1 surface instead of MUI's lighter overlay.
            backgroundImage: 'none',
            // A menu taller than the screen scrolls on Figma's divider-colored thumb.
            scrollbarWidth: 'thin',
            scrollbarColor: `${theme.palette.divider} ${theme.palette.action.hover}`,
            // Rows scrolled into view, by focus or otherwise, stay clear of a sticky subheader.
            [`&:has(.${listSubheaderClasses.sticky})`]: {
              scrollPaddingTop: 32,
            },
          }),
        },
      },
      MuiMenu: {
        styleOverrides: {
          // The Figma Menu's width; longer labels widen it.
          paper: {
            minWidth: 200,
          },
        },
      },
      MuiMenuItem: {
        styleOverrides: {
          // MUI's body1 labels on 40px rows; phones keep MUI's 48px touch rows, dense lists their 32px.
          root: ({ theme, ownerState }) => ({
            ...rowStateStyles(theme),
            ...(!ownerState.dense && {
              [theme.breakpoints.up('sm')]: {
                minHeight: 40,
              },
            }),
            '&.Mui-disabled': {
              opacity: 0.5,
            },
          }),
          // Polish styling override for the menu divider variant so the divider visual element is properly positioned and spaced
          divider: ({ theme }) => ({
            borderBottom: 'none',
            marginBottom: '16px !important',
            '&::after': {
              content: '""',
              position: 'absolute',
              right: 0,
              bottom: '-8px',
              left: 0,
              borderBottom: `1px solid ${theme.palette.divider}`,
            },
          }),
        },
      },
      MuiListItemButton: {
        styleOverrides: {
          root: ({ theme }) => rowStateStyles(theme),
        },
      },
      // The Figma List subheader: an overline label heading a run of rows.
      MuiListSubheader: {
        styleOverrides: {
          root: ({ theme }) => ({
            ...theme.typography.overline,
            minHeight: 32,
            paddingTop: theme.spacing(1),
            paddingBottom: theme.spacing(1),
          }),
        },
      },
      MuiOutlinedInput: {
        styleOverrides: {
          root: ({ theme, ownerState }) => ({
            ...theme.typography.inputText,
            borderRadius: theme.shape.borderRadiusSm,
            [`& .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 2,
              borderColor: theme.palette.dividers?.divider,
              padding: '0 6px',
              '& > legend > span:not(.notranslate)': {
                paddingLeft: 4,
                paddingRight: 4,
              },
            },
            [`&:hover .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 2,
              borderColor: theme.palette.dividers?.dividerStrong,
            },
            [`&.Mui-focused .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 2,
              borderColor: theme.palette.dividers?.dividerStronger,
            },
            [`&.Mui-disabled .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 2,
              borderColor: theme.palette.dividers?.divider,
            },
            [`&.Mui-error .${outlinedInputClasses.notchedOutline}`]: {
              borderWidth: 2,
              borderColor: theme.palette.error.main,
            },
            [`&.${outlinedInputClasses.adornedStart}`]: {
              paddingLeft: 10,
              '& > .MuiSvgIcon-root:first-of-type': {
                marginRight: '-4px',
              },
            },
            [`&.${outlinedInputClasses.adornedEnd}`]: {
              paddingRight: 10,
            },
            ...(ownerState.multiline && {
              padding: ownerState.size === 'small' ? '8px 12px' : '16px 12px',
            }),
          }),
          input: {
            lineHeight: 1.5,
            [`&:not(.${inputBaseClasses.inputMultiline})`]: {
              padding: '16px 12px',
              height: '1.5em',
            },
          },
          inputSizeSmall: {
            lineHeight: 1.5,
            [`&:not(.${inputBaseClasses.inputMultiline})`]: {
              padding: '8px 12px',
              height: '1.5em',
            },
          },
        },
      },
      MuiInputAdornment: {
        styleOverrides: {
          root: {
            '& .MuiIconButton-root': {
              margin: -8,
              width: 40,
              height: 40,
            },
            '& > span': {
              display: 'flex',
            },
          },
          positionStart: {
            marginRight: -4,
          },
          positionEnd: {
            marginLeft: -4,
          },
        },
      },
      MuiInputLabel: {
        styleOverrides: {
          root: ({ theme }) => ({
            ...theme.typography.inputText,
            '&:not(.MuiInputLabel-shrink)': {
              transform: 'translate(12px, 16px) scale(1)',
              '&.MuiInputLabel-sizeSmall': {
                transform: 'translate(12px, 8px) scale(1)',
              },
            },
          }),
          shrink: {
            fontWeight: 500,
            letterSpacing: '0.12px',
            lineHeight: '1',
            transform: 'translate(12px, -5px) scale(0.75)',
          },
        },
      },
      MuiFormGroup: {
        styleOverrides: {
          root: () => ({
            '> *:first-child': {
              marginTop: 0,
            },
          }),
        },
      },
      MuiFormControl: {
        styleOverrides: {
          root: ({ theme }) => ({
            '.MuiInputLabel-root': {
              color: theme.palette.text.secondary,
              '&.Mui-focused': {
                color: theme.palette.text.primary,
              },
            },
          }),
        },
      },
      MuiFormHelperText: {
        styleOverrides: {
          root: ({ theme }) => ({
            ...theme.typography.helperText,
            marginLeft: 0,
            marginRight: 0,
          }),
        },
      },
      MuiTabs: {
        styleOverrides: {
          root: {
            minHeight: '32px',
            '.MuiButtonBase-root': {
              fontSize: '16px',
              padding: '8px 12px',
            },
            '.MuiTabs-indicator': {
              height: '3px',
            },
            '.MuiTabScrollButton-root': {
              '&.Mui-disabled': {
                opacity: 0.1,
              },
            },
          },
        },
      },
      MuiDrawer: {
        styleOverrides: {
          paper: ({ theme }) => ({
            scrollbarWidth: 'thin',
            scrollbarColor: `${theme.palette.text.secondary} ${theme.palette.background.paper}`,
          }),
        },
      },
      MuiDialogTitle: {
        defaultProps: {
          component: 'h5',
          variant: 'h5',
        },
        styleOverrides: {
          root: {
            padding: BaseTheme.spacing(2),
          },
        },
      },
      MuiDialogContent: {
        styleOverrides: {
          root: {
            padding: BaseTheme.spacing(2),
            paddingTop: `${BaseTheme.spacing(2)} !important`,
          },
        },
      },
      MuiDialogActions: {
        styleOverrides: {
          root: {
            padding: BaseTheme.spacing(2),
          },
        },
      },
      MuiTooltip: {
        styleOverrides: {
          // Tooltips always render in the inverse mode: light app → dark surface, dark app → light surface
          // The inversion is centralized here so consumers inherit it via deepmerge without their own overrides.
          tooltip: ({ theme }) => {
            const inverted = invertedTokens(theme);
            return {
              ...theme.typography.caption,
              boxShadow: theme.shadows[8],
              backgroundColor: inverted.surfaces.elevation1,
              color: inverted.text.primary,
              // Links inside tooltips need the inverted accent
              '& .MuiLink-root': {
                color: inverted.text.accent1,
                textDecorationColor: inverted.text.accent1,
                '&:focus-visible': {
                  outline: `2px solid ${inverted.text.accent1}`,
                },
              },
            };
          },
          arrow: ({ theme }) => ({
            color: invertedTokens(theme).surfaces.elevation1,
          }),
        },
      },
      MuiChartsDataProvider: {
        defaultProps: {
          colors: CHART_SERIES_COLORS.map((key) => tokens.charts[key]),
        },
      },
      // Chart tooltips follow the same inverted surface as MuiTooltip
      MuiChartsTooltip: {
        styleOverrides: {
          paper: ({ theme }) => {
            const inverted = invertedTokens(theme);
            return {
              backgroundColor: inverted.surfaces.elevation1,
              color: inverted.text.primary,
              border: 'none',
              boxShadow: theme.shadows[8],
            };
          },
          table: ({ theme }) => ({
            '& caption': {
              borderBottomColor: invertedTokens(theme).lines.divider,
            },
          }),
          cell: ({ theme }) => {
            const inverted = invertedTokens(theme);
            return {
              color: inverted.text.primary,
              [`&.${chartsTooltipClasses.valueCell}, &.${chartsTooltipClasses.axisValueCell}`]:
                {
                  color: inverted.text.primary,
                },
            };
          },
        },
      },
      MuiLink: {
        styleOverrides: {
          root: {
            color: tokens.text.accent1,
            textDecorationColor: tokens.text.accent1,
            '&:hover': {
              opacity: 0.8,
            },
            '&:active': {
              opacity: 0.6,
            },
            '&:focus-visible': {
              outline: `2px solid ${tokens.text.accent1}`,
              outlineOffset: '2px',
              borderRadius: `${shape.borderRadiusXs}px`,
            },
          },
        },
      },
      MuiAccordion: {
        styleOverrides: {
          root: ({ theme }) => ({
            borderWidth: '1px',
            borderStyle: 'solid',
            borderColor: theme.palette.divider,
            borderRadius: theme.shape.borderRadiusMd,
            backgroundColor: theme.palette.action.hover,
            boxShadow: 'none',
            '&:before': {
              height: 0,
            },
            marginTop: '8px',
            '&.Mui-expanded': {
              marginTop: '8px',
            },
          }),
        },
      },
      MuiAccordionSummary: {
        styleOverrides: {
          root: () => ({
            '&.Mui-disabled': {
              opacity: '0.5 !important',
            },
          }),
        },
      },
      MuiPaper: {
        variants: [
          {
            props: { variant: 'dashed' },
            style: ({ theme }) => ({
              backgroundColor: 'transparent',
              backgroundImage: dashedOutline(
                theme.palette.divider,
                theme.shape.borderRadiusMd
              ),
              borderRadius: theme.shape.borderRadiusMd,
              boxShadow: 'none',
            }),
          },
        ],
      },
      MuiCard: {
        variants: [
          {
            props: { variant: 'grey' },
            style: ({ theme }) => ({
              border: `${theme.palette.dividers?.divider} 1px solid`,
              '.MuiCardHeader-root': {
                backgroundColor: theme.palette.surfaces?.low,
                borderBottomColor: theme.palette.dividers?.divider,
                borderBottomWidth: 1,
                borderBottomStyle: 'solid',
                padding: `${theme.spacing(1.5)} ${theme.spacing(2)}`,
                '.MuiTypography-root': {
                  ...theme.typography.sectionHeading,
                },
                '#database-icon, #network-node-icon': {
                  path: { fill: theme.palette.text.primary },
                },
              },
              '.MuiCardContent': {
                py: 1,
                px: 2,
              },
            }),
          },
        ],
      },
      MuiDateCalendar: {
        styleOverrides: {
          root: ({ theme }) => ({
            '.MuiPickersCalendarHeader-root': {
              marginTop: theme.spacing(2),
              marginBottom: theme.spacing(2),
            },
            '.MuiPickersCalendarHeader-label': {
              fontSize: theme.typography.inputText.fontSize,
              fontWeight: theme.typography.inputText.fontWeight,
            },
            '.MuiDayCalendar-weekDayLabel': {
              fontSize: theme.typography.helperText.fontSize,
              fontWeight: theme.typography.helperText.fontWeight,
              color: theme.palette.text.disabled,
            },
            '.MuiPickersDay-root': {
              fontSize: theme.typography.body2.fontSize,
              fontWeight: theme.typography.body2.fontWeight,
            },
          }),
        },
      },
      MuiMultiSectionDigitalClock: {
        styleOverrides: {
          root: () => ({
            '.MuiMultiSectionDigitalClockSection-root': {
              '&::after': {
                height: 'calc(100% - 40px - 2px)',
              },
            },
          }),
        },
      },
      MuiAlertTitle: {
        styleOverrides: {
          root: ({ theme }) => ({
            ...theme.typography.h6,
          }),
        },
      },
      MuiAlert: {
        styleOverrides: {
          root: ({ theme, ownerState: { color, severity } }) => {
            const key = (color ??
              severity ??
              'info') as keyof typeof theme.palette;
            const palette = theme.palette[key] as
              | { surface?: string; contrastText?: string }
              | undefined;
            const surface = palette?.surface;
            const isTranslucent = surface?.startsWith('rgba');
            const bg = isTranslucent
              ? {
                  background: `linear-gradient(${surface}, ${surface}), linear-gradient(${theme.palette.background.paper}, ${theme.palette.background.paper})`,
                }
              : { backgroundColor: surface };
            return {
              ...theme.typography.body1,
              minHeight: 40,
              borderRadius: theme.shape.borderRadiusSm,
              border: `1px solid ${theme.palette.dividers?.divider}`,
              ...bg,
              padding: '4px 8px',
              alignItems: 'center',
            };
          },
          icon: ({ theme, ownerState: { color, severity } }) => {
            const key = (color ??
              severity ??
              'info') as keyof typeof theme.palette;
            const palette = theme.palette[key] as
              | { contrastText?: string }
              | undefined;
            return {
              color: `${palette?.contrastText} !important`,
              padding: '8px 0',
              marginRight: 8,
            };
          },
          message: ({ theme, ownerState: { color, severity } }) => {
            const key = (color ??
              severity ??
              'info') as keyof typeof theme.palette;
            const palette = theme.palette[key] as
              | { contrastText?: string }
              | undefined;
            return {
              color: palette?.contrastText,
              padding: '8px 0',
              '& .MuiLink-root': {
                color: 'inherit',
                textDecorationColor: 'inherit',
                '&:focus-visible': {
                  outlineColor: 'currentColor',
                },
              },
            };
          },
        },
      },
      MuiChip: {
        styleOverrides: {
          // 1.5× the chip height, so short labels stay pill-shaped instead of round
          root: ({ ownerState }) => ({
            minWidth: ownerState.size === 'small' ? 36 : 48,
          }),
          filled: ({ theme, ownerState: { color } }) => {
            if (!color || color === 'default') {
              return {
                backgroundColor: theme.palette.action.focus,
                color: theme.palette.text.primary,
              };
            }
            const paletteColor = theme.palette[color];
            return {
              backgroundColor: paletteColor.surface,
              color: paletteColor.contrastText,
            };
          },
          outlined: ({ theme, ownerState: { color } }) => {
            const base = { backgroundColor: 'transparent' };
            if (!color || color === 'default') {
              return {
                ...base,
                color: theme.palette.text.primary,
                borderColor: theme.palette.text.primary,
              };
            }
            const tone =
              color === 'warning'
                ? theme.palette.warning.main
                : theme.palette[color].light;
            return { ...base, color: tone, borderColor: tone };
          },
          label: ({ theme, ownerState }) => ({
            ...(ownerState.size === 'small'
              ? theme.typography.helperText
              : theme.typography.inputText),
            paddingLeft: ownerState.size === 'small' ? 5 : 7,
            paddingRight: ownerState.size === 'small' ? 5 : 7,
          }),
          avatar: ({ ownerState }) => ({
            width: 24,
            height: 24,
            marginLeft: ownerState.size === 'small' ? 0 : 4,
            marginRight: ownerState.size === 'small' ? -1 : -3,
          }),
          deleteIcon: ({ theme, ownerState }) => {
            const isSmall = ownerState.size === 'small';
            const iconSize = isSmall ? 16 : 20;
            return {
              display: 'inline-flex',
              alignItems: 'center',
              justifyContent: 'center',
              padding: isSmall ? 4 : 6,
              marginLeft: isSmall ? -5 : -7,
              marginRight: 0,
              cursor: 'pointer',
              color: theme.palette.text.disabled,
              '& > svg': {
                width: iconSize,
                height: iconSize,
                fontSize: iconSize,
              },
              '&:hover': {
                color: theme.palette.text.primary,
              },
            };
          },
        },
      },
      MuiTableHead: {
        styleOverrides: {
          root: () => ({
            '.MuiBadge-overlapCircular': {
              backgroundColor: 'transparent',
            },
          }),
        },
      },
    },
  };
};

export default baseThemeOptions;
