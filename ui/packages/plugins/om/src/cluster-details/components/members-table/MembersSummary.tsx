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
import { Messages } from '../../ClusterDetails.messages';
import { SectionHeader } from '../section-header';

export const MembersSummary = ({ cluster }: { cluster: OmClusterRow }) => (
  <SectionHeader
    title={Messages.members.title}
    sx={{ mb: 0 }}
    caption={
      <Stack component="span" direction="row" gap={1.5}>
        <span data-testid="om-members-reachable">
          {Messages.members.reachable(
            cluster.up_services,
            cluster.total_services
          )}
        </span>
        <Box
          component="span"
          color={cluster.down_services ? 'error.main' : 'success.main'}
        >
          {cluster.down_services
            ? Messages.members.down(cluster.down_services)
            : Messages.members.allHealthy}
        </Box>
      </Stack>
    }
  />
);
