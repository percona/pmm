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
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import StorageOutlinedIcon from '@mui/icons-material/StorageOutlined';
import { memberHost } from '../../../cluster-events';
import type { OmService } from '../../../types';
import { memberReplicaSet } from '../../ClusterDetails.utils';
import { IconLabel } from '../icon-label';

/** Where a reading comes from: the member's host and, unless it is a router, its replica set. */
export const MemberLocation = ({ service }: { service: OmService }) => {
  const replicaSet = memberReplicaSet(service);
  return (
    <Stack
      component="span"
      direction="row"
      columnGap={1.5}
      flexWrap="wrap"
      sx={{ minWidth: 0, maxWidth: '100%' }}
      data-testid="om-member-location"
    >
      <IconLabel icon={<DnsOutlinedIcon />} label={memberHost(service)} />
      {replicaSet && (
        <IconLabel icon={<StorageOutlinedIcon />} label={replicaSet} />
      )}
    </Stack>
  );
};
