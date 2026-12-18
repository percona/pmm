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

import Box from '@mui/material/Box';
import Typography from '@mui/material/Typography';
import type { OmClusterHealth } from '../../../types';
import { Messages } from '../../ClusterDetails.messages';

const HEALTH_TONE: Record<OmClusterHealth, string> = {
  critical: 'error.light',
  // Neutral, as the header's health badge draws unknown.
  unknown: 'text.secondary',
  healthy: 'text.secondary',
};

/** The top of each server in the rack, in the drawing's coordinates. */
const SERVER_ROWS = [52, 124, 196];

/** The cluster's name over a server rack and its data, in the cluster's health tone. */
export const ClusterIllustration = ({
  name,
  health,
}: {
  name: string;
  health: OmClusterHealth;
}) => (
  <Box
    sx={{ width: 200, color: HEALTH_TONE[health] }}
    data-testid="om-cluster-diagram"
  >
    <Typography
      variant="body2"
      sx={{
        mx: '2%',
        mb: 1,
        px: 2,
        py: 0.25,
        border: 1.5,
        borderColor: HEALTH_TONE[health],
        borderRadius: 4,
        bgcolor: 'background.paper',
        color: 'text.primary',
        fontFamily: 'monospace',
        fontWeight: 500,
        textAlign: 'center',
        overflow: 'hidden',
        textOverflow: 'ellipsis',
        whiteSpace: 'nowrap',
      }}
    >
      {name}
    </Typography>
    <Box
      component="svg"
      viewBox="229 34 192 248"
      role="img"
      aria-label={Messages.glance.illustration}
      sx={{ display: 'block', width: '100%', overflow: 'visible' }}
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
    >
      <rect
        data-diagram="rack"
        x={240}
        y={36}
        width={166}
        height={234}
        rx={12}
        strokeWidth={2.5}
      />
      {SERVER_ROWS.map((y) => (
        <g key={y}>
          <rect
            data-diagram="row"
            x={248}
            y={y}
            width={150}
            height={58}
            rx={8}
          />
          <circle cx={268} cy={y + 29} r={5} />
          <circle cx={286} cy={y + 29} r={5} />
          <line x1={306} x2={382} y1={y + 22} y2={y + 22} />
          <line x1={306} x2={358} y1={y + 36} y2={y + 36} />
        </g>
      ))}
      <Box
        component="g"
        sx={{ fill: (theme) => theme.palette.background.paper }}
      >
        <path d="M343 200 V270 A38 10 0 0 0 419 270 V200" />
        <ellipse cx={381} cy={200} rx={38} ry={10} />
      </Box>
      <path d="M343 223.3 A38 10 0 0 0 419 223.3" />
      <path d="M343 246.7 A38 10 0 0 0 419 246.7" />
    </Box>
  </Box>
);
