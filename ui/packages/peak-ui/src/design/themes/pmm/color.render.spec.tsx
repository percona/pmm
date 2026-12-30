import { screen } from '@testing-library/react';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import CssBaseline from '@mui/material/CssBaseline';
import Link from '@mui/material/Link';
import TableCell from '@mui/material/TableCell';
import TextField from '@mui/material/TextField';
import {
  createTheme,
  decomposeColor,
  getContrastRatio,
  hexToRgb,
} from '@mui/material/styles';
import { describe, expect, it } from 'vitest';
import Table from '../../../components/table';
import {
  colorOf,
  nameColumns,
  renderInPmm as renderInPmmMode,
} from '../../../test-utils';
import pmmThemeOptions from './PmmTheme';
import { pmmColorTokens } from './pmm-color-tokens';

const COLORS = [
  'primary',
  'secondary',
  'error',
  'warning',
  'info',
  'success',
] as const;

// What a translucent color looks like over an opaque background.
const blend = (color: string, background: string) => {
  const channels = (value: string) =>
    decomposeColor(value.startsWith('#') ? hexToRgb(value) : value)
      .values as number[];
  const [r, g, b, alpha = 1] = channels(color);
  const base = channels(background);
  const mixed = [r, g, b].map((channel, i) =>
    Math.round(channel * alpha + base[i] * (1 - alpha))
  );
  return `rgb(${mixed.join(', ')})`;
};

describe.each(['light', 'dark'] as const)('pmm theme colors, %s', (mode) => {
  const theme = createTheme(pmmThemeOptions(mode));
  const tokens = pmmColorTokens[mode];
  const surfaces = [tokens.canvas, tokens.surface, tokens.surfaceSubtle];
  const renderInPmm = (ui: React.ReactNode) => renderInPmmMode(ui, mode);

  it('builds the palette from the tokens', () => {
    expect(theme.palette.background).toEqual({
      default: tokens.canvas,
      paper: tokens.surface,
    });
    expect(theme.palette.text.primary).toBe(tokens.text);
    expect(theme.palette.text.secondary).toBe(tokens.textSecondary);
    expect(theme.palette.divider).toBe(tokens.border);
    expect(theme.palette.action.hover).toBe(tokens.hover);
    expect(theme.palette.action.selected).toBe(tokens.selected);
  });

  it.each(surfaces)('keeps text and control borders readable on %s', (bg) => {
    expect(getContrastRatio(tokens.text, bg)).toBeGreaterThanOrEqual(4.5);
    expect(getContrastRatio(tokens.textSecondary, bg)).toBeGreaterThanOrEqual(
      4.5
    );
    expect(getContrastRatio(tokens.controlBorder, bg)).toBeGreaterThanOrEqual(
      3
    );
  });

  it.each([tokens.canvas, tokens.surface])(
    'keeps links, primary and error text readable on %s',
    (bg) => {
      renderInPmm(<Link href="#">Docs</Link>);
      const link = getComputedStyle(screen.getByRole('link')).color;

      expect(getContrastRatio(link, bg)).toBeGreaterThanOrEqual(4.5);
      expect(
        getContrastRatio(theme.palette.primary.main, bg)
      ).toBeGreaterThanOrEqual(4.5);
      expect(
        getContrastRatio(theme.palette.error.main, bg)
      ).toBeGreaterThanOrEqual(4.5);
    }
  );

  it.each(COLORS)('keeps contained %s button labels readable', (color) => {
    renderInPmm(
      <Button variant="contained" color={color}>
        Save
      </Button>
    );
    const style = getComputedStyle(screen.getByRole('button'));

    const { main, dark } = theme.palette[color];

    expect(
      getContrastRatio(blend(style.color, main), main)
    ).toBeGreaterThanOrEqual(4.5);
    const hoverLabel = theme.palette.getContrastText(dark);
    expect(
      getContrastRatio(blend(hoverLabel, dark), dark)
    ).toBeGreaterThanOrEqual(4.5);
  });

  it.each(COLORS)('keeps outlined %s chips readable', (color) => {
    renderInPmm(<Chip variant="outlined" color={color} label="Preview" />);
    const chip = screen
      .getByText('Preview')
      .closest('.MuiChip-root') as HTMLElement;

    expect(
      getContrastRatio(getComputedStyle(chip).color, tokens.surface)
    ).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps secondary text readable on selected rows', () => {
    const row = blend(tokens.selected, tokens.surface);

    expect(getContrastRatio(tokens.textSecondary, row)).toBeGreaterThanOrEqual(
      4.5
    );
  });

  it('paints selected table rows with the neutral token', () => {
    renderInPmm(
      <Table
        tableName="rows"
        noDataMessage="No rows"
        columns={nameColumns}
        data={[{ name: 'mysql-1' }]}
        enableRowSelection
        state={{ rowSelection: { 0: true } }}
      />
    );

    expect(
      getComputedStyle(screen.getByRole('cell', { name: 'mysql-1' }))
        .backgroundColor
    ).toBe(colorOf(tokens.selected));
  });

  it('tints hovered rows of material-react-table only', () => {
    renderInPmm(
      <Table
        tableName="rows"
        noDataMessage="No rows"
        columns={nameColumns}
        data={[{ name: 'mysql-1' }]}
      />
    );
    const root = theme.components?.MuiTableRow?.styleOverrides?.root as (
      props: unknown
    ) => Record<string, unknown>;
    const hovers = Object.keys(root({ theme, ownerState: {} })).filter(
      (selector) => !selector.includes('Mui-selected')
    );

    expect(hovers).toEqual(['.MuiTableBody-root &[data-index]:hover > td']);
    expect(
      screen.getByRole('cell', { name: 'mysql-1' }).closest('tr')
    ).toHaveAttribute('data-index');
  });

  it('colors inline code with the secondary text token', () => {
    renderInPmm(
      <>
        <CssBaseline />
        <code>pmm-admin</code>
      </>
    );

    expect(getComputedStyle(screen.getByText('pmm-admin')).color).toBe(
      colorOf(tokens.textSecondary)
    );
  });

  it('outlines fields with the control border and fills table headers', () => {
    renderInPmm(
      <>
        <TextField label="Name" />
        <table>
          <thead className="MuiTableHead-root">
            <tr>
              <TableCell variant="head" component="th">
                Name
              </TableCell>
            </tr>
          </thead>
        </table>
      </>
    );
    const outline = document.querySelector(
      '.MuiOutlinedInput-notchedOutline'
    ) as HTMLElement;

    expect(getComputedStyle(outline).borderTopColor).toBe(
      colorOf(tokens.controlBorder)
    );
    expect(
      getComputedStyle(screen.getByRole('columnheader')).backgroundColor
    ).toBe(colorOf(tokens.surfaceSubtle));
  });
});
