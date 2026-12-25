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
import { CLUSTER_TYPE_LABEL, clusterPath } from '../../../constants';
import {
  clusterDisplayName,
  environmentLabel,
} from '../../../fleet-clusters-tab/FleetClustersTab.utils';
import type { OmClusterRow } from '../../../types';
import { useOmBase } from '../../../useOmBase';
import { Messages } from '../../ClusterDetails.messages';
import { Switcher, type SwitcherOption } from './Switcher';

const option = (cluster: OmClusterRow, to: string): SwitcherOption => ({
  id: cluster.id,
  label: clusterDisplayName(cluster),
  secondary: [CLUSTER_TYPE_LABEL[cluster.type], environmentLabel(cluster)].join(
    ' · '
  ),
  health: cluster.health,
  to,
});

export const ClusterSwitcher = ({
  current,
  clusters,
}: {
  current: OmClusterRow;
  clusters: OmClusterRow[];
}) => {
  const base = useOmBase();
  const options = useMemo(
    () =>
      [...clusters]
        .sort((a, b) =>
          clusterDisplayName(a).localeCompare(clusterDisplayName(b))
        )
        .map((cluster) => option(cluster, clusterPath(base, cluster.id))),
    [base, clusters]
  );
  return (
    <Switcher
      current={option(current, '')}
      options={options}
      copy={Messages.switcher}
      testId="om-cluster-switcher"
    />
  );
};
