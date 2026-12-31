import Box from '@mui/material/Box';
import type { ChartColor } from '@percona/peak-ui';
import type { FC } from 'react';
import { Messages } from './blocks.messages';
import type { Unit } from './blocks.types';
import { formatValue } from './blocks.utils';
import type { SeriesStats } from './seriesStats';

const COLUMNS = ['min', 'avg', 'max', 'last'] as const;

interface SeriesTableProps {
  series: { name: string; color: ChartColor; stats: SeriesStats }[];
  unit?: Unit;
}

// The legend of a chart, with the numbers of each series. A name wraps, digits never do.
export const SeriesTable: FC<SeriesTableProps> = ({ series, unit }) => (
  <Box
    sx={{
      containerType: 'inline-size',
      position: 'relative',
      '@media print': { containerType: 'normal' },
    }}
  >
    <Box
      component="table"
      // The roles stay when a narrow card lays out the rows as a grid.
      role="table"
      aria-label={Messages.seriesTable}
      sx={{
        width: '100%',
        borderCollapse: 'collapse',
        typography: 'caption',
        fontVariantNumeric: 'tabular-nums',
        '& :is(th, td)': {
          p: 0,
          pl: 1.5,
          pb: 0.5,
          textAlign: 'right',
          verticalAlign: 'top',
          whiteSpace: 'nowrap',
        },
        '& thead th': { fontWeight: 'inherit', color: 'text.secondary' },
        '& th:first-of-type': {
          width: '100%',
          pl: 0,
          textAlign: 'left',
          fontWeight: 'inherit',
          whiteSpace: 'normal',
          overflowWrap: 'anywhere',
        },
        // Too narrow for a name next to its numbers: it goes above them.
        '@container (max-width: 479px)': {
          display: 'grid',
          gridTemplateColumns: 'repeat(4, auto)',
          '& :is(thead, tbody, tr)': { display: 'contents' },
          '& th:first-of-type': { gridColumn: '1 / -1', pb: 0 },
          // Without room for both, a unit goes below its number.
          '& td': { whiteSpace: 'normal' },
          '& td:first-of-type, & th:nth-of-type(2)': { pl: 0 },
          // Only for screen readers.
          '& thead th:first-of-type': {
            position: 'absolute',
            width: '1px',
            clipPath: 'inset(50%)',
            overflow: 'hidden',
            whiteSpace: 'nowrap',
          },
        },
      }}
    >
      <thead role="rowgroup">
        <tr role="row">
          <th role="columnheader" scope="col">
            {Messages.series}
          </th>
          {COLUMNS.map((column) => (
            <th key={column} role="columnheader" scope="col">
              {Messages.stats[column]}
            </th>
          ))}
        </tr>
      </thead>
      <tbody role="rowgroup">
        {series.map(({ name, color, stats }, i) => (
          <tr key={i} role="row">
            <th role="rowheader" scope="row">
              <Box
                component="span"
                aria-hidden
                sx={{
                  display: 'inline-block',
                  width: 14,
                  mr: 0.75,
                  verticalAlign: 'middle',
                  // A border also prints without background graphics.
                  borderTop: 2,
                  borderColor:
                    color === 'primary' ? 'primary.main' : `charts.${color}`,
                }}
              />
              {name}
            </th>
            {COLUMNS.map((column) => (
              <td key={column} role="cell">
                {formatValue(stats[column], unit)}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </Box>
  </Box>
);
