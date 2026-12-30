import { barClasses } from '@mui/x-charts/BarChart';
import { lineClasses } from '@mui/x-charts/LineChart';
import SparklineTooltip from './sparkline-tooltip';

export const SPARKLINE_MARGIN = { top: 2, right: 0, bottom: 0, left: 0 };
export const SPARKLINE_HIDDEN = { 'aria-hidden': true };
export const SPARKLINE_ISOLATED_POINT_RADIUS = 2;
export const SPARKLINE_SLOTS = { tooltip: SparklineTooltip };
// All-zero data keeps the chart for keyboard and tooltip, under a dotted baseline instead of its marks.
export const SPARKLINE_FLAT_Y_AXIS = { min: 0, max: 1 };
export const SPARKLINE_FLAT_SX = {
  [`& .${lineClasses.line}, & .${lineClasses.area}, & .${barClasses.element}`]:
    { visibility: 'hidden' },
};
