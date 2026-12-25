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
import { formatTimestamp } from '@pmm-extensions/framework';
import { formatCompactNumber, formatMillis } from '../../../format';
import type { OmClusterRow } from '../../../types';
import { WRITE_LATENCY_THRESHOLD_MS } from '../../ClusterDetails.constants';
import { Messages } from '../../ClusterDetails.messages';
import type {
  ClusterMetrics,
  MetricsStatus,
  ShardedMetrics,
} from '../../ClusterDetails.types';
import {
  busiestRouter,
  slowestMember,
  worstMajorityLag,
} from '../../ClusterDetails.utils';
import { GlanceTile } from '../glance-tile';
import { MemberLocation } from '../member-location';

const { glance } = Messages;

const LatencyLine = ({
  label,
  reading,
}: {
  label: string;
  reading: ReturnType<typeof slowestMember>;
}) =>
  reading && (
    <Stack component="span" direction="row" columnGap={1} flexWrap="wrap">
      <span>{label}</span>
      <MemberLocation service={reading.service} />
    </Stack>
  );

/** The right-hand tiles of a sharded cluster: latency, majority commit lag and router connections. */
export const ShardedGlanceTiles = ({
  cluster,
  metrics,
  sharded,
  status,
  metricsStatus,
}: {
  cluster: OmClusterRow;
  metrics?: ClusterMetrics;
  sharded?: ShardedMetrics;
  /** Of the sharded readings, merged with the cluster's. */
  status: MetricsStatus;
  /** Of the cluster's readings alone, which hold the routers' current connections. */
  metricsStatus: MetricsStatus;
}) => {
  const read = slowestMember(cluster, sharded?.readLatencyMs);
  const write = slowestMember(cluster, sharded?.writeLatencyMs);
  const slowest = Math.max(read?.ms ?? 0, write?.ms ?? 0);
  const commitLag = worstMajorityLag(cluster, sharded?.shards);
  const router = busiestRouter(cluster, metrics?.members, sharded?.routerPeaks);
  const flowControl =
    sharded?.flowControlLagged === undefined
      ? null
      : sharded.flowControlLagged
        ? glance.flowControlOn
        : glance.flowControlOff;

  return (
    <>
      <GlanceTile
        title={glance.latency}
        metricsStatus={status}
        value={
          read || write
            ? [
                read && `${glance.read} ${formatMillis(read.ms)}`,
                write && `${glance.write} ${formatMillis(write.ms)}`,
              ]
                .filter(Boolean)
                .join(' · ')
            : sharded && glance.noLatency
        }
        status={
          read || write
            ? slowest > WRITE_LATENCY_THRESHOLD_MS
              ? 'error'
              : 'success'
            : undefined
        }
        details={[
          <LatencyLine key="read" label={glance.read} reading={read} />,
          <LatencyLine key="write" label={glance.write} reading={write} />,
          (read || write) && glance.lastMinutes,
        ]}
      />
      <GlanceTile
        title={glance.majorityLag}
        metricsStatus={status}
        value={commitLag && formatMillis(commitLag.ms)}
        details={[
          commitLag?.shard,
          commitLag?.othersMs !== undefined &&
            glance.othersBelow(formatMillis(commitLag.othersMs)),
          flowControl,
        ]}
      />
      <GlanceTile
        title={glance.connectionPool}
        metricsStatus={metricsStatus}
        value={router && formatCompactNumber(router.connections)}
        details={[
          router && <MemberLocation key="router" service={router.service} />,
          // The peak is read less often than the current count, which can pass it in between.
          router?.peak &&
            (router.connections >= router.peak.connections
              ? glance.peak(formatCompactNumber(router.connections), glance.now)
              : glance.peak(
                  formatCompactNumber(router.peak.connections),
                  formatTimestamp(new Date(router.peak.at).toISOString())
                    ?.display ?? ''
                )),
        ]}
      />
    </>
  );
};
