import { screen } from '@testing-library/react';
import Alert from '@mui/material/Alert';
import Autocomplete from '@mui/material/Autocomplete';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import Dialog from '@mui/material/Dialog';
import LinearProgress from '@mui/material/LinearProgress';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Paper from '@mui/material/Paper';
import MuiTable from '@mui/material/Table';
import TableBody from '@mui/material/TableBody';
import TableCell from '@mui/material/TableCell';
import TableContainer from '@mui/material/TableContainer';
import TableHead from '@mui/material/TableHead';
import TableRow from '@mui/material/TableRow';
import TextField from '@mui/material/TextField';
import Tooltip from '@mui/material/Tooltip';
import { describe, expect, it } from 'vitest';
import Table from '../../../components/table/table';
import { nameColumns, renderInPmm } from '../../../test-utils';

// The floating shadow, as computed styles list it.
const FLOATING_SHADOW_LIGHT =
  '0px 1px 2px rgba(20, 18, 24, 0.06),0px 8px 24px rgba(20, 18, 24, 0.12)';

// A color as computed styles report it.
const colorOf = (color: string) => {
  const probe = document.createElement('div');
  probe.style.backgroundColor = color;
  return probe.style.backgroundColor;
};

describe('pmm theme shapes', () => {
  it.each(['contained', 'outlined'] as const)(
    'gives %s buttons 8px corners, a 1px border and no shadow',
    (variant) => {
      renderInPmm(<Button variant={variant}>Save</Button>);
      const style = getComputedStyle(screen.getByRole('button'));

      expect(style.borderRadius).toBe('8px');
      expect(style.borderTopWidth).toBe('1px');
      expect(style.boxShadow).toBe('none');
    }
  );

  it('outlines text fields with an 8px, 1px hairline', () => {
    renderInPmm(<TextField label="Name" />);
    const outline = document.querySelector(
      '.MuiOutlinedInput-notchedOutline'
    ) as HTMLElement;
    const root = document.querySelector(
      '.MuiOutlinedInput-root'
    ) as HTMLElement;

    expect(getComputedStyle(outline).borderTopWidth).toBe('1px');
    expect(getComputedStyle(root).borderRadius).toBe('8px');
  });

  it.each([
    [false, '1px'],
    [true, '2px'],
  ] as const)(
    'outlines an invalid field (focused: %s) at %s',
    (focused, width) => {
      renderInPmm(<TextField label="Name" error focused={focused} />);
      const outline = document.querySelector(
        '.MuiOutlinedInput-notchedOutline'
      ) as HTMLElement;

      expect(getComputedStyle(outline).borderTopWidth).toBe(width);
    }
  );

  it('rounds menu items 6px inside a floating menu', () => {
    renderInPmm(
      <Menu open anchorEl={document.body}>
        <MenuItem>Edit</MenuItem>
      </Menu>
    );
    const paper = document.querySelector('.MuiPopover-paper') as HTMLElement;

    expect(getComputedStyle(screen.getByRole('menuitem')).borderRadius).toBe(
      '6px'
    );
    expect(getComputedStyle(paper).boxShadow).toBe(FLOATING_SHADOW_LIGHT);
  });

  it.each([
    [
      'autocomplete lists',
      <Autocomplete
        key="autocomplete"
        open
        options={['mysql-1']}
        renderInput={(params) => <TextField {...params} label="Service" />}
      />,
      '.MuiAutocomplete-paper',
    ],
    [
      'tooltips',
      <Tooltip key="tooltip" open title="Details">
        <span>Info</span>
      </Tooltip>,
      '.MuiTooltip-tooltip',
    ],
  ] as const)('floats %s on the same shadow as menus', (_, ui, selector) => {
    renderInPmm(ui);

    expect(getComputedStyle(document.querySelector(selector)!).boxShadow).toBe(
      FLOATING_SHADOW_LIGHT
    );
  });

  it('exposes the drawn radii as shape tokens without scaling numeric sx radii', () => {
    const { theme } = renderInPmm(<span />);

    expect(theme.shape).toMatchObject({
      borderRadius: 5,
      borderRadiusSm: 6,
      borderRadiusMd: 8,
      borderRadiusLg: 12,
    });
  });

  it('rounds dialogs 12px with a hairline and the floating shadow', () => {
    renderInPmm(
      <Dialog open>
        <span>Body</span>
      </Dialog>
    );
    const paper = document.querySelector('.MuiDialog-paper') as HTMLElement;
    const style = getComputedStyle(paper);

    expect(style.borderRadius).toBe('12px');
    expect(style.borderTopWidth).toBe('1px');
    expect(style.boxShadow).toBe(FLOATING_SHADOW_LIGHT);
  });

  it('keeps full-screen dialogs square and borderless', () => {
    renderInPmm(
      <Dialog open fullScreen>
        <span>Body</span>
      </Dialog>
    );
    const style = getComputedStyle(
      document.querySelector('.MuiDialog-paper') as HTMLElement
    );

    expect(style.borderRadius).toBe('0px');
    expect(style.borderTopWidth).toBe('0px');
  });

  it.each([
    ['cards', <Card key="card" data-testid="surface" />, '12px'],
    ['papers', <Paper key="paper" data-testid="surface" />, '8px'],
    ['alerts', <Alert key="alert" data-testid="surface" />, '8px'],
  ] as const)('rounds %s %s', (_, ui, radius) => {
    renderInPmm(ui);

    expect(getComputedStyle(screen.getByTestId('surface')).borderRadius).toBe(
      radius
    );
  });

  it('keeps elevated papers on the surface color in dark mode', () => {
    renderInPmm(<Paper elevation={8} data-testid="surface" />, 'dark');

    expect(
      getComputedStyle(screen.getByTestId('surface')).backgroundImage
    ).toBe('none');
  });

  it('frames tables like cards, with a muted header and no line under the last row', () => {
    const { theme } = renderInPmm(
      <TableContainer data-testid="frame">
        <MuiTable>
          <TableHead>
            <TableRow>
              <TableCell>Name</TableCell>
            </TableRow>
          </TableHead>
          <TableBody>
            <TableRow>
              <TableCell>mysql-1</TableCell>
            </TableRow>
            <TableRow>
              <TableCell>mysql-2</TableCell>
            </TableRow>
          </TableBody>
        </MuiTable>
      </TableContainer>
    );
    const frame = getComputedStyle(screen.getByTestId('frame'));

    expect(frame.borderTopWidth).toBe('1px');
    expect(frame.borderRadius).toBe('12px');
    const header = getComputedStyle(screen.getByRole('columnheader'));
    const tint = theme.palette.action.hover;
    expect(header.backgroundColor).toBe(
      colorOf(theme.palette.background.paper)
    );
    expect(header.backgroundImage).toBe(`linear-gradient(${tint}, ${tint})`);
    expect(
      getComputedStyle(screen.getByText('mysql-1')).borderBottomWidth
    ).not.toBe('0px');
    expect(
      getComputedStyle(screen.getByText('mysql-2')).borderBottomWidth
    ).toBe('0px');
  });

  it('keeps the line under the last row of a table without a frame', () => {
    renderInPmm(
      <MuiTable>
        <TableBody>
          <TableRow>
            <TableCell>mysql-1</TableCell>
          </TableRow>
        </TableBody>
      </MuiTable>
    );

    expect(
      getComputedStyle(screen.getByText('mysql-1')).borderBottomWidth
    ).not.toBe('0px');
  });

  it('drops the line under the last row when a collapsed detail panel follows it', () => {
    renderInPmm(
      <Table
        tableName="services"
        columns={nameColumns}
        data={[{ name: 'mysql-1' }, { name: 'mysql-2' }]}
        renderDetailPanel={() => <span>Details</span>}
      />
    );

    expect(
      getComputedStyle(screen.getByText('mysql-1').closest('td')!)
        .borderBottomStyle
    ).toBe('solid');
    expect(
      getComputedStyle(screen.getByText('mysql-2').closest('td')!)
        .borderBottomStyle
    ).toBe('none');
  });

  it('draws progress bars thin and fully rounded', () => {
    renderInPmm(<LinearProgress variant="determinate" value={40} />);
    const style = getComputedStyle(screen.getByRole('progressbar'));

    expect(style.height).toBe('6px');
    expect(style.borderRadius).toBe('999px');
  });
});
