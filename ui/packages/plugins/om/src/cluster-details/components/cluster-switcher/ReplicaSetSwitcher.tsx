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
import { shardPath } from '../../../constants';
import { shardRow } from '../../../topology';
import type { OmClusterRow } from '../../../types';
import { useOmBase } from '../../../useOmBase';
import { Messages } from '../../ClusterDetails.messages';
import { replicaSetNames } from '../../ClusterDetails.utils';
import { Switcher, type SwitcherOption } from './Switcher';

/** The replica sets of one sharded cluster: its shards, then its config servers. */
export const ReplicaSetSwitcher = ({
  cluster,
  current,
}: {
  cluster: OmClusterRow;
  current: string;
}) => {
  const base = useOmBase();
  const options = useMemo(
    () =>
      replicaSetNames(cluster).map((name): SwitcherOption => {
        const row = shardRow(cluster, name);
        return {
          id: name,
          label: name,
          secondary: Messages.replicaSetSwitcher.kind(
            row?.services[0]?.process_role === 'PROCESS_ROLE_CONFIGSVR'
          ),
          health: row?.health ?? 'unknown',
          to: shardPath(base, cluster.id, name),
        };
      }),
    [base, cluster]
  );
  return (
    <Switcher
      current={
        options.find((option) => option.id === current) ?? {
          id: current,
          label: current,
          health: 'unknown',
          to: '',
        }
      }
      options={options}
      copy={Messages.replicaSetSwitcher}
      testId="om-replica-set-switcher"
    />
  );
};
