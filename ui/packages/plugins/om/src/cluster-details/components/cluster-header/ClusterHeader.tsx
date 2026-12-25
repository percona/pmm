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

import type { ReactElement, ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import InsightsIcon from '@mui/icons-material/Insights';
import LocationOnOutlinedIcon from '@mui/icons-material/LocationOnOutlined';
import StorageOutlinedIcon from '@mui/icons-material/StorageOutlined';
import { Chip } from '@percona/peak-ui';
import { OmBreadcrumbs } from '../../../components/OmBreadcrumbs';
import { CLUSTER_TYPE_LABEL, clusterPath } from '../../../constants';
import { ClusterHealthBadge } from '../../../fleet-clusters-tab/components/cluster-health-badge';
import { TYPE_ICON } from '../../../fleet-clusters-tab/components/cluster-type-cell/ClusterTypeCell.constants';
import { ClusterVersionCell } from '../../../fleet-clusters-tab/components/cluster-version-cell';
import { environmentLabel } from '../../../fleet-clusters-tab/FleetClustersTab.utils';
import type { OmClusterRow } from '../../../types';
import { useOmBase } from '../../../useOmBase';
import { Messages } from '../../ClusterDetails.messages';
import type { ClusterMetrics } from '../../ClusterDetails.types';
import {
  buildConnectionString,
  clusterDashboardPath,
  detailsTitle,
  shardCount,
  singleReplicaSet,
} from '../../ClusterDetails.utils';
import { ClusterSwitcher, ReplicaSetSwitcher } from '../cluster-switcher';
import { ConnectionStringField } from '../connection-string-field';
import { IconLabel } from '../icon-label';

const HeaderChip = ({
  icon,
  label,
  title,
}: {
  icon?: ReactElement;
  label: ReactNode;
  title?: string;
}) => (
  <Chip
    size="small"
    variant="outlined"
    label={icon ? <IconLabel icon={icon} label={label} /> : label}
    title={title}
  />
);

export const ClusterHeader = ({
  cluster,
  clusters,
  parent,
  title,
  metrics,
  aside,
}: {
  cluster: OmClusterRow;
  clusters: OmClusterRow[];
  parent?: OmClusterRow;
  title: string;
  metrics?: ClusterMetrics;
  /** Shown after the chips, or on a row of its own when both do not fit. */
  aside?: ReactNode;
}) => {
  const base = useOmBase();
  const replicaSet = singleReplicaSet(cluster);
  const connectionString = buildConnectionString(cluster);
  const typeLabel = CLUSTER_TYPE_LABEL[cluster.type];
  const members = Messages.header.members(cluster.total_services);

  return (
    <Stack gap={1.5}>
      {parent ? (
        <OmBreadcrumbs
          parents={[
            { label: Messages.fleet, to: base },
            { label: detailsTitle(parent), to: clusterPath(base, parent.id) },
          ]}
          current={<ReplicaSetSwitcher cluster={parent} current={title} />}
        />
      ) : (
        <OmBreadcrumbs
          parents={[{ label: Messages.fleet, to: base }]}
          current={<ClusterSwitcher current={cluster} clusters={clusters} />}
        />
      )}
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        justifyContent="space-between"
        alignItems={{ md: 'center' }}
        gap={2}
      >
        <Stack direction="row" alignItems="center" gap={1.5} flexWrap="wrap">
          <Typography variant="h4" component="h1">
            {title}
          </Typography>
          <ClusterHealthBadge health={cluster.health} />
        </Stack>
        <Button
          component={RouterLink}
          to={clusterDashboardPath(cluster)}
          variant="outlined"
          startIcon={<InsightsIcon />}
          sx={{ alignSelf: { xs: 'flex-start', md: 'center' } }}
        >
          {Messages.header.dashboard}
        </Button>
      </Stack>
      <Stack
        direction="row"
        alignItems="center"
        columnGap={2}
        rowGap={1}
        flexWrap="wrap"
      >
        <Stack
          direction="row"
          gap={1}
          flexWrap="wrap"
          sx={{ flexGrow: 1 }}
          data-testid="om-cluster-chips"
        >
          {typeLabel && (
            <HeaderChip
              icon={TYPE_ICON[cluster.type]}
              label={
                replicaSet ? (
                  <Stack direction="row" gap={1.5} component="span">
                    <span>{typeLabel}</span>
                    <IconLabel icon={<HubOutlinedIcon />} label={replicaSet} />
                  </Stack>
                ) : (
                  typeLabel
                )
              }
              title={replicaSet ? Messages.header.replicaSet : undefined}
            />
          )}
          <HeaderChip
            label={
              cluster.type === 'CLUSTER_TYPE_SHARDED' ? (
                <Stack direction="row" gap={1.5} component="span">
                  <IconLabel
                    icon={<StorageOutlinedIcon />}
                    label={Messages.header.shards(shardCount(cluster))}
                  />
                  <IconLabel icon={<DnsOutlinedIcon />} label={members} />
                </Stack>
              ) : (
                members
              )
            }
          />
          {cluster.versions.length > 0 && (
            <HeaderChip label={<ClusterVersionCell cluster={cluster} />} />
          )}
          {metrics?.fcv !== undefined && (
            <HeaderChip
              label={Messages.header.fcv(metrics.fcv.toFixed(1))}
              title={Messages.header.fcvTitle}
            />
          )}
          <HeaderChip
            label={environmentLabel(cluster)}
            title={Messages.header.environment}
          />
          {metrics?.region && (
            <HeaderChip
              icon={<LocationOnOutlinedIcon fontSize="small" />}
              label={metrics.region}
              title={Messages.header.region}
            />
          )}
        </Stack>
        {aside}
      </Stack>
      {connectionString && <ConnectionStringField value={connectionString} />}
    </Stack>
  );
};
