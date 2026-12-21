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

import { type ReactElement, useMemo } from 'react';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DnsOutlinedIcon from '@mui/icons-material/DnsOutlined';
import HubOutlinedIcon from '@mui/icons-material/HubOutlined';
import { toClusterRows } from '../../../topology';
import { useOmTopology } from '../../../topologyHooks';
import { Messages } from '../../FleetClustersTab.messages';

const Count = ({ icon, label }: { icon: ReactElement; label: string }) => (
  <Stack direction="row" alignItems="center" gap={0.5}>
    {icon}
    <span>{label}</span>
  </Stack>
);

export const FleetClustersSummary = ({
  fallback,
}: {
  /** Shown until the fleet has loaded, or while it holds no cluster. */
  fallback: React.ReactNode;
}) => {
  const { data } = useOmTopology();
  const rows = useMemo(() => toClusterRows(data), [data]);
  if (!rows.length) {
    return fallback;
  }
  const members = rows.reduce((sum, row) => sum + row.total_services, 0);
  return (
    <Typography
      variant="body2"
      color="text.secondary"
      component="div"
      data-testid="om-fleet-summary"
      sx={{
        display: 'flex',
        gap: 2,
        flexWrap: 'wrap',
        '& .MuiSvgIcon-root': { fontSize: 16 },
      }}
    >
      <Count
        icon={<HubOutlinedIcon />}
        label={Messages.summary.clusters(rows.length)}
      />
      <Count
        icon={<DnsOutlinedIcon />}
        label={Messages.summary.members(members)}
      />
    </Typography>
  );
};
