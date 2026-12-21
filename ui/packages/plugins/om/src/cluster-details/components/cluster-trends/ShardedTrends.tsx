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
import Stack from '@mui/material/Stack';
import type { OmClusterRow } from '../../../types';
import { useClusterHistory } from '../../useClusterTrends';
import type { ShardedMetricsState } from '../../useShardedMetrics';
import { OplogVsLag } from '../oplog-vs-lag';
import { ShardBalance } from '../shard-balance';
import { ShardedWorkload } from '../sharded-workload';

/** The narrowest card that fits the Shard balance columns with an 11-character shard name. */
const MIN_CARD_PX = 608;

/** Shard balance beside the routers' workload where both fit, then the 7-day oplog and lag history. */
export const ShardedTrends = ({
  cluster,
  sharded,
}: {
  cluster: OmClusterRow;
  sharded: ShardedMetricsState;
}) => {
  const history = useClusterHistory(cluster);
  return (
    <Stack gap={3}>
      <Box
        sx={{
          display: 'grid',
          gap: 3,
          gridTemplateColumns: `repeat(auto-fit, minmax(min(100%, ${MIN_CARD_PX}px), 1fr))`,
          alignItems: 'stretch',
        }}
      >
        <ShardBalance cluster={cluster} sharded={sharded} />
        <ShardedWorkload cluster={cluster} />
      </Box>
      <OplogVsLag history={history} />
    </Stack>
  );
};
