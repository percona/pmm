import { render, screen } from '@testing-library/react';
import InputBase from '@mui/material/InputBase';
import MenuItem from '@mui/material/MenuItem';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import { type MRT_ColumnDef } from 'material-react-table';
import { describe, expect, it } from 'vitest';
import Table from '../../../components/table/table';
import ThemeContextProvider from '../../theme-context-provider';
import pmmThemeOptions from './PmmTheme';

type Row = { name: string };

const columns: MRT_ColumnDef<Row>[] = [{ header: 'Name', accessorKey: 'name' }];

const renderInPmm = (ui: React.ReactNode) =>
  render(
    <ThemeContextProvider themeOptions={pmmThemeOptions}>
      {ui}
    </ThemeContextProvider>
  );

describe('pmm theme text on whole-pixel lines', () => {
  it('sets menu items at 13px on a 20px line', () => {
    renderInPmm(<MenuItem>Item</MenuItem>);
    const style = getComputedStyle(screen.getByRole('menuitem'));

    expect(style.fontSize).toBe('0.8125rem');
    expect(style.lineHeight).toBe('1.5385');
  });

  it('sets tabs at 13px on a 16px line', () => {
    renderInPmm(
      <Tabs value={0}>
        <Tab label="Services" />
      </Tabs>
    );
    const style = getComputedStyle(screen.getByRole('tab'));

    expect(style.fontSize).toBe('0.8125rem');
    expect(style.lineHeight).toBe('1.2308');
  });

  it('sets plain inputs at 14px on a 21px line', () => {
    const { container } = renderInPmm(<InputBase />);
    const style = getComputedStyle(
      container.querySelector('.MuiInputBase-root')!
    );

    expect(style.fontSize).toBe('0.875rem');
    expect(style.lineHeight).toBe('1.5');
  });

  it('sets table body cells at 13px on a 20px line', () => {
    renderInPmm(
      <Table<Row>
        tableName="pmm-typography-test"
        columns={columns}
        data={[{ name: 'node-1' }]}
      />
    );
    const style = getComputedStyle(screen.getByText('node-1').closest('td')!);

    expect(style.fontSize).toBe('0.8125rem');
    expect(style.lineHeight).toBe('1.5385');
  });
});
