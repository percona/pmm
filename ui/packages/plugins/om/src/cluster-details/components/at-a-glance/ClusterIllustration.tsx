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
import { DatabaseClusterIllustration } from '@percona/peak-ui';
import { Messages } from '../../ClusterDetails.messages';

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
    <DatabaseClusterIllustration
      titleAccess={Messages.glance.illustration}
      sx={{ fontSize: 200 }}
    />
  </Box>
);
