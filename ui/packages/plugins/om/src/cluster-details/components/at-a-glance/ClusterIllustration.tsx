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
import { Messages } from '../../ClusterDetails.messages';

const SERVERS = [24, 92, 160];

/** Decoration between the tiles: the cluster's name over a server rack and its data. */
export const ClusterIllustration = ({ name }: { name: string }) => (
  <Box
    sx={{
      width: 220,
      color: 'text.secondary',
      textAlign: 'center',
    }}
  >
    <Typography
      variant="body2"
      sx={{
        fontFamily: 'monospace',
        border: 1,
        borderColor: 'divider',
        borderRadius: 4,
        px: 2,
        py: 0.5,
        mb: 1,
        overflow: 'hidden',
        textOverflow: 'ellipsis',
        whiteSpace: 'nowrap',
      }}
    >
      {name}
    </Typography>
    <svg
      viewBox="0 0 200 250"
      width="200"
      role="img"
      aria-label={Messages.glance.illustration}
      fill="none"
      stroke="currentColor"
      strokeWidth={3}
    >
      <rect x={20} y={8} width={130} height={234} rx={18} />
      {SERVERS.map((y) => (
        <g key={y}>
          <rect x={34} y={y} width={102} height={54} rx={8} />
          <circle cx={52} cy={y + 27} r={6} />
          <circle cx={70} cy={y + 27} r={6} />
          <line x1={86} y1={y + 20} x2={124} y2={y + 20} />
          <line x1={86} y1={y + 34} x2={112} y2={y + 34} />
        </g>
      ))}
      <ellipse cx={150} cy={170} rx={38} ry={12} />
      <path d="M112 170 v52 a38 12 0 0 0 76 0 v-52" />
      <path d="M112 188 a38 12 0 0 0 76 0" />
      <path d="M112 206 a38 12 0 0 0 76 0" />
    </svg>
  </Box>
);
