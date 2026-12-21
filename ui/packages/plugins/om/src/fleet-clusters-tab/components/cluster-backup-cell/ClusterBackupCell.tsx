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

import { useMemo } from 'react';
import { BackupBadge } from '../../../components/BackupBadge';
import {
  pbmByClusterId,
  pbmSummaryOf,
  useClusterPbmSummaries,
} from '../../../pbmHooks';
import type { OmClusterRow } from '../../../types';

export const ClusterBackupCell = ({ cluster }: { cluster: OmClusterRow }) => {
  const { data: summaries } = useClusterPbmSummaries();
  const byCluster = useMemo(() => pbmByClusterId(summaries), [summaries]);
  return (
    <BackupBadge summary={pbmSummaryOf(cluster.om_cluster_id, byCluster)} />
  );
};
