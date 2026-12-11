import {
  alpha,
  createTheme,
  ThemeProvider,
  type Theme,
} from '@mui/material/styles';
import { Page } from 'components/page';
import type { PageProps } from 'components/page/Page.types';
import type { FC, ReactNode } from 'react';

type ToneColor =
  | 'primary'
  | 'secondary'
  | 'error'
  | 'info'
  | 'success'
  | 'warning';

const isTone = (color?: string): color is ToneColor =>
  !!color && color !== 'default';

/**
 * The AI pages are dense: they read larger than PMM's defaults, and on white the shared
 * theme's pale outlined chips and 55% secondary text fall below readable contrast.
 */
export const aiPageTheme = (outer: Theme): Theme => {
  const light = outer.palette.mode === 'light';
  const { pxToRem } = outer.typography;

  return createTheme(outer, {
    palette: light
      ? { text: { secondary: alpha(outer.palette.text.primary, 0.74) } }
      : {},
    typography: {
      subtitle1: { fontSize: pxToRem(18), lineHeight: 1.4 },
      subtitle2: { fontSize: pxToRem(16), lineHeight: 1.45 },
      body2: { fontSize: pxToRem(15), lineHeight: 1.5 },
      caption: { fontSize: pxToRem(14), lineHeight: 1.4 },
      helperText: { fontSize: pxToRem(13), lineHeight: 1.3 },
      inputLabel: { fontSize: pxToRem(13) },
    },
    components: {
      MuiChip: {
        styleOverrides: {
          outlined: ({
            ownerState: { color },
          }: {
            ownerState: { color?: string };
          }) => {
            if (!isTone(color)) {
              return {
                backgroundColor: 'transparent',
                color: outer.palette.text.primary,
                borderColor: outer.palette.text.primary,
              };
            }
            const tone = light
              ? outer.palette[color].dark
              : color === 'warning'
                ? outer.palette.warning.main
                : outer.palette[color].light;
            return {
              backgroundColor: 'transparent',
              color: tone,
              borderColor: tone,
            };
          },
        },
      },
      MuiTableCell: {
        styleOverrides: {
          body: { fontSize: pxToRem(16) },
        },
      },
      MuiToggleButton: {
        styleOverrides: {
          root: { fontSize: pxToRem(14) },
        },
      },
    },
  });
};

/** The AI pages' reading scale and contrast, for AI content inside another page (Inventory, Settings). */
export const AiThemeScope: FC<{ children: ReactNode }> = ({ children }) => (
  <ThemeProvider theme={aiPageTheme}>{children}</ThemeProvider>
);

/** The PMM page, with the AI pages' reading scale and contrast. */
export const AiPage: FC<PageProps> = (props) => (
  <AiThemeScope>
    <Page maxWidth="full" surface="canvas" {...props} />
  </AiThemeScope>
);
