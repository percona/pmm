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
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import { memberHost } from '../../../cluster-events';
import { CLUSTER_TYPE_LABEL } from '../../../constants';
import { OPLOG_WARN_SECONDS } from '../../../fleet-clusters-tab/FleetClustersTab.constants';
import { clusterDisplayName } from '../../../fleet-clusters-tab/FleetClustersTab.utils';
import {
  formatAge,
  formatBytes,
  formatCompactDuration,
  formatMillis,
} from '../../../format';
import type { OmClusterRow } from '../../../types';
import { Messages } from '../../ClusterDetails.messages';
import type { ClusterMetrics, MetricsStatus } from '../../ClusterDetails.types';
import {
  failoverCandidates,
  lowestFreeDisk,
  memberLag,
  memberQuorum,
} from '../../ClusterDetails.utils';
import { formatLag } from './AtAGlance.utils';
import { ClusterIllustration } from './ClusterIllustration';
import { GlanceConnectors } from './GlanceConnectors';
import { GlanceTile, type TileStatus } from '../glance-tile';
import { SectionHeader } from '../section-header';

const { glance } = Messages;

export const AtAGlance = ({
  cluster,
  metrics,
  metricsStatus,
}: {
  cluster: OmClusterRow;
  metrics?: ClusterMetrics;
  metricsStatus: MetricsStatus;
}) => {
  const oplogSeconds = cluster.min_oplog_window_seconds;
  const oplog =
    oplogSeconds != null ? formatCompactDuration(oplogSeconds) : undefined;
  const disk = lowestFreeDisk(cluster, metrics?.members);
  const [candidate, next] = failoverCandidates(cluster);
  const quorum = memberQuorum(cluster);
  const quorumStatus: TileStatus =
    quorum.up < quorum.total ? 'error' : 'success';
  const pitr =
    metrics?.pitrEnabled === undefined
      ? null
      : metrics.pitrEnabled
        ? glance.pitrOn
        : glance.pitrOff;

  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="om-at-a-glance">
      <SectionHeader
        title={glance.title(CLUSTER_TYPE_LABEL[cluster.type] ?? '')}
      />
      <Box
        sx={{
          position: 'relative',
          display: 'grid',
          rowGap: 2,
          columnGap: { xs: 2, md: 5 },
          gridTemplateColumns: {
            xs: '1fr',
            sm: '1fr 1fr',
            md: 'minmax(0, 1fr) auto minmax(0, 1fr)',
          },
          alignItems: 'center',
        }}
      >
        <GlanceConnectors />
        <Stack gap={2} data-glance-side="left">
          <GlanceTile
            title={glance.minOplog}
            value={oplog}
            status={
              (oplogSeconds ?? Infinity) < OPLOG_WARN_SECONDS
                ? 'error'
                : 'success'
            }
            details={[
              cluster.min_oplog_window_host,
              oplog &&
                glance.oplogTarget(formatCompactDuration(OPLOG_WARN_SECONDS)),
            ]}
          />
          <GlanceTile
            title={glance.backup}
            metricsStatus={metricsStatus}
            value={
              metrics &&
              (metrics.lastBackupAt
                ? formatAge(metrics.lastBackupAt)
                : glance.noBackup)
            }
            details={[pitr]}
          />
          <GlanceTile
            title={glance.freeDisk}
            metricsStatus={metricsStatus}
            value={disk && formatBytes(disk.bytes)}
            details={[
              disk?.host,
              disk?.daysLeft !== undefined &&
                glance.daysLeft(Math.floor(disk.daysLeft)),
            ]}
          />
        </Stack>
        <Box
          sx={{ display: { xs: 'none', md: 'block' }, position: 'relative' }}
        >
          <ClusterIllustration
            name={clusterDisplayName(cluster)}
            health={cluster.health}
          />
        </Box>
        <Stack gap={2} data-glance-side="right">
          <GlanceTile
            title={glance.writeLatency}
            metricsStatus={metricsStatus}
            value={
              metrics?.writeLatencyMs !== undefined
                ? formatMillis(metrics.writeLatencyMs)
                : metrics?.writesIdle
                  ? glance.noWrites
                  : undefined
            }
            details={[
              glance.lastMinutes,
              metrics?.writeLatencyBaselineMs !== undefined &&
                glance.baseline(formatMillis(metrics.writeLatencyBaselineMs)),
            ]}
          />
          {cluster.type === 'CLUSTER_TYPE_REPLICA_SET' && (
            <>
              <GlanceTile
                title={glance.failover}
                value={candidate ? memberHost(candidate) : glance.noFailover}
                status={candidate ? 'success' : 'error'}
                details={
                  candidate && [
                    glance.lag(formatLag(memberLag(candidate))),
                    next &&
                      glance.next(memberHost(next), formatLag(memberLag(next))),
                    glance.priorityUnknown,
                  ]
                }
              />
              <GlanceTile
                title={glance.membersUp}
                value={`${quorum.up} / ${quorum.total}`}
                status={quorumStatus}
                details={[
                  glance.majority(quorum.majority),
                  glance.tolerates(quorum.tolerates),
                ]}
              />
            </>
          )}
        </Stack>
      </Box>
    </Paper>
  );
};
