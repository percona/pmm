import { useXScale, useYScale } from '@mui/x-charts/hooks';
import { SPARKLINE_ISOLATED_POINT_RADIUS } from './sparkline.constants';

interface SparklineIsolatedPointsProps {
  /** The points with a gap on both sides, each drawn as a dot. */
  points: { time: Date; value: number }[];
  /** Fill color of the dots, the same as the line. */
  color: string;
}

// A point with a gap on both sides has no segment to draw, so it gets a dot.
const SparklineIsolatedPoints = ({
  points,
  color,
}: SparklineIsolatedPointsProps) => {
  const xScale = useXScale<'time'>();
  const yScale = useYScale<'linear'>();

  return (
    <g data-isolated-points>
      {points.map(({ time, value }) => (
        <circle
          key={time.getTime()}
          cx={xScale(time)}
          cy={yScale(value)}
          r={SPARKLINE_ISOLATED_POINT_RADIUS}
          fill={color}
        />
      ))}
    </g>
  );
};

export default SparklineIsolatedPoints;
