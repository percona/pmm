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

import type { ReactElement } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import Box from '@mui/material/Box';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import ChevronRightIcon from '@mui/icons-material/ChevronRight';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import RouterOutlinedIcon from '@mui/icons-material/RouterOutlined';
import SdStorageOutlinedIcon from '@mui/icons-material/SdStorageOutlined';
import SettingsOutlinedIcon from '@mui/icons-material/SettingsOutlined';
import StorageOutlinedIcon from '@mui/icons-material/StorageOutlined';
import { shardPath } from '../../../constants';
import { formatBytes } from '../../../format';
import type { OmClusterRow, OmService } from '../../../types';
import { useOmBase } from '../../../useOmBase';
import { Messages } from '../../ClusterDetails.messages';
import type {
  MemberGroup,
  MemberGroupKind,
  ShardMetrics,
} from '../../ClusterDetails.types';
import { IconLabel } from '../icon-label';

const { members: copy } = Messages;

const GROUP_ICON: Record<MemberGroupKind, ReactElement | null> = {
  routers: <RouterOutlinedIcon fontSize="small" />,
  config: <SettingsOutlinedIcon fontSize="small" />,
  shard: <StorageOutlinedIcon fontSize="small" />,
  other: null,
};

/** A group row of the sharded Members table: what the group is, its size and its down members. */
export const MemberGroupHeader = ({
  cluster,
  group,
  members,
  shards,
}: {
  cluster: OmClusterRow;
  group: MemberGroup;
  members: OmService[];
  /** A sharded cluster's readings by replica set name. */
  shards?: Record<string, ShardMetrics>;
}) => {
  const base = useOmBase();
  const sizeBytes = group.replicaSet
    ? shards?.[group.replicaSet]?.sizeBytes
    : undefined;
  const down = members.filter(
    (service) => service.status === 'SERVICE_STATUS_DOWN'
  ).length;
  const icon = GROUP_ICON[group.kind];
  const title = (
    <Typography variant="subtitle2" component="h3">
      {group.label}
    </Typography>
  );
  return (
    <Stack
      direction="row"
      alignItems="center"
      gap={1.5}
      sx={{ width: 'max-content' }}
      data-testid="om-member-group"
    >
      {icon && (
        <Box sx={{ display: 'flex', color: 'text.secondary' }}>{icon}</Box>
      )}
      {group.replicaSet ? (
        <Link
          component={RouterLink}
          to={shardPath(base, cluster.id, group.replicaSet)}
          underline="hover"
          aria-label={copy.openReplicaSet(group.replicaSet)}
          sx={{ display: 'inline-flex', alignItems: 'center' }}
        >
          {title}
          <ChevronRightIcon fontSize="small" />
        </Link>
      ) : (
        title
      )}
      <Typography
        component="span"
        variant="body2"
        color="text.secondary"
        sx={{ display: 'inline-flex', gap: 1.5 }}
      >
        {group.kind === 'routers' ? (
          <IconLabel
            icon={<RouterOutlinedIcon />}
            label={copy.routerCount(members.length)}
          />
        ) : (
          <>
            {group.kind === 'config' && group.replicaSet && (
              <IconLabel icon={<HubOutlinedIcon />} label={group.replicaSet} />
            )}
            <IconLabel
              icon={<DnsOutlinedIcon />}
              label={copy.groupCount(members.length)}
            />
            {sizeBytes !== undefined && (
              <IconLabel
                icon={<SdStorageOutlinedIcon />}
                label={formatBytes(sizeBytes)}
              />
            )}
          </>
        )}
      </Typography>
      {down > 0 && (
        <Typography
          component="span"
          variant="body2"
          color="error.main"
          data-testid="om-member-group-critical"
        >
          {copy.critical(down)}
        </Typography>
      )}
    </Stack>
  );
};
