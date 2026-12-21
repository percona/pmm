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
import type { OmClusterRow } from '../../../types';
import { useClusterTrends } from '../../useClusterTrends';
import { OplogVsLag } from '../oplog-vs-lag';
import { WorkloadRouting } from '../workload-routing';

/** The oplog and lag history beside the last hour's workload, for a replica set or standalone. */
export const ClusterTrends = ({ cluster }: { cluster: OmClusterRow }) => {
  const { history, workload } = useClusterTrends(cluster);
  return (
    <Box
      sx={{
        display: 'grid',
        gap: 3,
        gridTemplateColumns: { xs: '1fr', xl: 'repeat(2, minmax(0, 1fr))' },
        alignItems: 'start',
      }}
    >
      <OplogVsLag history={history} />
      <WorkloadRouting cluster={cluster} workload={workload} />
    </Box>
  );
};
