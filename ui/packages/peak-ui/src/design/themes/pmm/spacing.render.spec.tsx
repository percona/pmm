import { render, screen } from '@testing-library/react';
import Autocomplete from '@mui/material/Autocomplete';
import Dialog from '@mui/material/Dialog';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogTitle from '@mui/material/DialogTitle';
import IconButton from '@mui/material/IconButton';
import MuiTable from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableRow from '@mui/material/TableRow';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import TextField from '@mui/material/TextField';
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

describe('pmm theme spacing', () => {
  it.each([
    ['small', '28px'],
    ['medium', '32px'],
    ['large', '36px'],
  ] as const)('sizes %s icon buttons at %s', (size, box) => {
    renderInPmm(<IconButton size={size} aria-label="Refresh" />);
    const style = getComputedStyle(screen.getByRole('button'));

    expect(style.width).toBe(box);
    expect(style.height).toBe(box);
    expect(style.padding).toBe('6px');
  });

  it.each([
    ['medium', '9.5px 12px', 'translate(12px, 9.5px) scale(1)'],
    ['small', '5.5px 12px', 'translate(12px, 5.5px) scale(1)'],
  ] as const)(
    'pads %s text fields to the field height and aligns the label',
    (size, padding, transform) => {
      renderInPmm(<TextField label="Name" size={size} />);

      expect(getComputedStyle(screen.getByRole('textbox')).padding).toBe(
        padding
      );
      expect(
        getComputedStyle(screen.getByText('Name', { selector: 'label' }))
          .transform
      ).toBe(transform);
    }
  );

  it('pads multiline text fields like single-line ones', () => {
    const { container } = renderInPmm(<TextField label="Notes" multiline />);
    const root = container.querySelector('.MuiOutlinedInput-root')!;

    expect(getComputedStyle(root).padding).toBe('9.5px 12px');
  });

  it.each([
    ['medium', '2px'],
    ['small', '3px'],
  ] as const)('trims %s autocomplete fields to %s', (size, padding) => {
    const { container } = renderInPmm(
      <Autocomplete
        size={size}
        options={['mysql-1']}
        renderInput={(params) => <TextField {...params} label="Service" />}
      />
    );
    const style = getComputedStyle(
      container.querySelector('.MuiAutocomplete-inputRoot')!
    );

    expect(style.paddingTop).toBe(padding);
    expect(style.paddingBottom).toBe(padding);
  });

  it('keeps a selected chip inside a 40px autocomplete field', () => {
    renderInPmm(
      <Autocomplete
        multiple
        options={['mysql-1']}
        value={['mysql-1']}
        renderInput={(params) => <TextField {...params} label="Services" />}
      />
    );
    const chip = getComputedStyle(
      screen.getByText('mysql-1').closest('.MuiAutocomplete-tag')!
    );

    expect(chip.marginTop).toBe('2px');
    expect(chip.marginBottom).toBe('2px');
  });

  it('sets tabs at 40px', () => {
    const { container } = renderInPmm(
      <Tabs value={0}>
        <Tab label="Services" />
      </Tabs>
    );

    expect(
      getComputedStyle(container.querySelector('.MuiTabs-root')!).minHeight
    ).toBe('40px');
    expect(getComputedStyle(screen.getByRole('tab')).minHeight).toBe('40px');
    expect(getComputedStyle(screen.getByRole('tab')).padding).toBe('10px 12px');
  });

  it('pads dialogs 20px at the sides', () => {
    renderInPmm(
      <Dialog open>
        <DialogTitle>Delete service</DialogTitle>
        <DialogContent>Are you sure?</DialogContent>
        <DialogActions>Actions</DialogActions>
      </Dialog>
    );

    expect(
      getComputedStyle(screen.getByRole('heading', { name: 'Delete service' }))
        .padding
    ).toBe('16px 20px 0px');
    expect(getComputedStyle(screen.getByText('Are you sure?')).padding).toBe(
      '12px 20px'
    );
    expect(getComputedStyle(screen.getByText('Actions')).padding).toBe(
      '0px 20px 16px'
    );
  });

  it.each([
    ['medium', '10px 12px'],
    ['small', '6px 12px'],
  ] as const)('pads %s table cells %s', (size, padding) => {
    renderInPmm(
      <MuiTable size={size}>
        <TableBody>
          <TableRow>
            <TableCell>node-1</TableCell>
          </TableRow>
        </TableBody>
      </MuiTable>
    );

    expect(getComputedStyle(screen.getByText('node-1')).padding).toBe(padding);
  });

  it('pads peak-ui Table cells over material-react-table', () => {
    renderInPmm(
      <Table<Row>
        tableName="pmm-spacing-test"
        columns={columns}
        data={[{ name: 'node-1' }]}
      />
    );
    const body = getComputedStyle(screen.getByText('node-1').closest('td')!);
    const head = getComputedStyle(screen.getByText('Name').closest('th')!);

    expect(body.padding).toBe('10px 12px');
    expect(head.paddingLeft).toBe('12px');
    expect(head.paddingRight).toBe('12px');
  });

  it('trims cells holding an icon button and leaves detail panels alone', () => {
    const { container } = renderInPmm(
      <Table<Row>
        tableName="pmm-spacing-test"
        columns={columns}
        data={[{ name: 'node-1' }]}
        enableRowActions
        renderRowActions={() => <IconButton aria-label="Edit" />}
        renderDetailPanel={() => 'Details'}
      />
    );
    const actions = getComputedStyle(
      screen.getByRole('button', { name: 'Edit' }).closest('td')!
    );
    const detail = getComputedStyle(
      container.querySelector('td.Mui-TableBodyCell-DetailPanel')!
    );

    expect(actions.paddingTop).toBe('4px');
    expect(actions.paddingBottom).toBe('4px');
    expect(detail.paddingTop).not.toBe('10px');
  });
});
