import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import { createTheme, ThemeProvider } from '@mui/material/styles';
import type { PaletteMode } from '@mui/material/styles';
import type { MRT_ColumnDef } from 'material-react-table';
import { getThemeOptions } from './design';

export const testTheme = createTheme(getThemeOptions('base')('light'));

export const renderInTheme = (node: ReactNode) =>
  render(<ThemeProvider theme={testTheme}>{node}</ThemeProvider>);

export const renderInPmm = (node: ReactNode, mode: PaletteMode = 'light') => {
  const theme = createTheme(getThemeOptions('pmm')(mode));
  return {
    theme,
    ...render(<ThemeProvider theme={theme}>{node}</ThemeProvider>),
  };
};

// A color as computed styles report it.
export const colorOf = (color: string) => {
  const probe = document.createElement('div');
  probe.style.color = color;
  return probe.style.color;
};

// The smallest peak-ui Table, for specs about how a theme draws one.
export type NameRow = { name: string };
export const nameColumns: MRT_ColumnDef<NameRow>[] = [
  { header: 'Name', accessorKey: 'name' },
];
