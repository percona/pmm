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
import Typography from '@mui/material/Typography';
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
  memberHost,
  memberLag,
  memberQuorum,
  minOplogWindow,
} from '../../ClusterDetails.utils';
import { formatLag } from './AtAGlance.utils';
import { ClusterIllustration } from './ClusterIllustration';
import { GlanceTile, type TileStatus } from '../glance-tile';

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
  const oplog = minOplogWindow(cluster);
  const disk = lowestFreeDisk(cluster, metrics?.members);
  const [candidate, next] = failoverCandidates(cluster);
  const quorum = memberQuorum(cluster);
  const quorumStatus: TileStatus =
    quorum.up < quorum.majority
      ? 'error'
      : quorum.up < quorum.total
        ? 'warning'
        : 'success';
  const pitr =
    metrics?.pitrEnabled === undefined
      ? null
      : metrics.pitrEnabled
        ? glance.pitrOn
        : glance.pitrOff;

  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="om-at-a-glance">
      <Typography variant="h6" component="h2" sx={{ mb: 2 }}>
        {glance.title(CLUSTER_TYPE_LABEL[cluster.type] ?? '')}
      </Typography>
      <Box
        sx={{
          display: 'grid',
          gap: 2,
          gridTemplateColumns: {
            xs: '1fr',
            sm: '1fr 1fr',
            md: 'minmax(0, 1fr) auto minmax(0, 1fr)',
          },
          alignItems: 'center',
        }}
      >
        <Stack gap={2}>
          <GlanceTile
            title={glance.minOplog}
            value={oplog && formatCompactDuration(oplog.seconds)}
            status={
              oplog && oplog.seconds < OPLOG_WARN_SECONDS
                ? 'warning'
                : 'success'
            }
            details={[
              oplog?.host,
              oplog &&
                glance.oplogTarget(formatCompactDuration(OPLOG_WARN_SECONDS)),
            ]}
          />
          <GlanceTile
            title={glance.backup}
            metricsStatus={metricsStatus}
            value={metrics?.lastBackupAt && formatAge(metrics.lastBackupAt)}
            details={[!metrics?.lastBackupAt && glance.noBackup, pitr]}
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
        <Box sx={{ display: { xs: 'none', md: 'block' } }}>
          <ClusterIllustration name={clusterDisplayName(cluster)} />
        </Box>
        <Stack gap={2}>
          <GlanceTile
            title={glance.writeLatency}
            metricsStatus={metricsStatus}
            value={
              metrics?.writeLatencyMs === undefined
                ? undefined
                : formatMillis(metrics.writeLatencyMs)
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
