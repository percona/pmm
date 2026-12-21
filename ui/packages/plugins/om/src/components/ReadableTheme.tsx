/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import type { ReactNode } from 'react';
import type { ChipProps } from '@mui/material/Chip';
import {
  type Theme,
  ThemeProvider,
  alpha,
  createTheme,
} from '@mui/material/styles';

/** Light mode only: secondary text, links and outlined chips dark enough to read on cards. */
export const readableTheme = (outer: Theme): Theme =>
  outer.palette.mode !== 'light'
    ? outer
    : createTheme(outer, {
        palette: {
          text: { secondary: alpha(outer.palette.text.primary, 0.8) },
        },
        components: {
          MuiLink: {
            styleOverrides: {
              root: {
                color: outer.palette.info.main,
                textDecorationColor: outer.palette.info.main,
              },
            },
          },
          MuiChip: {
            styleOverrides: {
              outlined: ({
                theme,
                ownerState: { color },
              }: {
                theme: Theme;
                ownerState: ChipProps;
              }) => {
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
        },
      });

/** Applies `readableTheme` to the Fleet and cluster details pages. */
export const ReadableTheme = ({ children }: { children: ReactNode }) => (
  <ThemeProvider theme={readableTheme}>{children}</ThemeProvider>
);
