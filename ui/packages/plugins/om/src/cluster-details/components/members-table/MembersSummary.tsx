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

import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { OmClusterRow } from '../../../types';
import { Messages } from '../../ClusterDetails.messages';

export const MembersSummary = ({ cluster }: { cluster: OmClusterRow }) => (
  <Stack direction="row" alignItems="baseline" gap={1.5} flexWrap="wrap">
    <Typography variant="h6" component="h2">
      {Messages.members.title}
    </Typography>
    <Typography
      variant="body2"
      color="text.secondary"
      data-testid="om-members-reachable"
    >
      {Messages.members.reachable(cluster.up_services, cluster.total_services)}
    </Typography>
    <Typography
      variant="body2"
      color={cluster.down_services ? 'error.main' : 'success.main'}
    >
      {cluster.down_services
        ? Messages.members.down(cluster.down_services)
        : Messages.members.allHealthy}
    </Typography>
  </Stack>
);
