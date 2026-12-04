import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import { ChartsLabelMark } from '@mui/x-charts/ChartsLabel';

export interface LegendItem {
  /** Text next to the swatch. */
  label: string;
  /** Color of the swatch. */
  color: string;
  /** Draws the swatch dashed, for a reference line. */
  dashed?: boolean;
}

interface TimeSeriesChartLegendProps {
  /** The entries, in display order. */
  items: LegendItem[];
}

const DASHED = { '& path': { strokeDasharray: '2 2', strokeLinecap: 'butt' } };

// The x-charts legend lists series only, so it cannot show the threshold line.
const TimeSeriesChartLegend = ({ items }: TimeSeriesChartLegendProps) => (
  <Box
    component="ul"
    sx={{
      display: 'flex',
      flexWrap: 'wrap',
      gap: 2,
      m: 0,
      p: 0,
      listStyle: 'none',
    }}
  >
    {items.map(({ label, color, dashed }, index) => (
      <Box
        component="li"
        key={index}
        sx={{ display: 'flex', alignItems: 'center', gap: 0.75 }}
      >
        <ChartsLabelMark
          type="line"
          color={color}
          aria-hidden
          sx={dashed ? DASHED : undefined}
        />
        <Typography variant="caption">{label}</Typography>
      </Box>
    ))}
  </Box>
);

export default TimeSeriesChartLegend;
