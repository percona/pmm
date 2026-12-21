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

import { Link as RouterLink } from 'react-router-dom';
import Box from '@mui/material/Box';
import Link from '@mui/material/Link';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import LocalFireDepartmentIcon from '@mui/icons-material/LocalFireDepartment';
import type { MRT_ColumnDef } from 'material-react-table';
import { withTooltip } from '../../../components/HeaderTooltip';
import { Unavailable } from '../../../components/Unavailable';
import { formatBytes, formatRate, formatShare } from '../../../format';
import { Messages } from '../../ClusterDetails.messages';
import type {
  ShardBalanceRow,
  ShardLoad,
  ShardShare,
} from '../../ClusterDetails.shards';
import type { MetricsStatus } from '../../ClusterDetails.types';
import { missingReason } from '../../ClusterDetails.utils';

const { shardBalance: copy } = Messages;

export interface ShardTableRow extends ShardBalanceRow {
  path: string;
  status: MetricsStatus;
}

/** A reading's bar, filled to its share, and its value beside it, or below it in a narrow column. */
const ShareCell = ({
  reading,
  format,
  color,
  status,
}: {
  reading: ShardShare;
  format: (value: number) => string;
  color: string;
  status: MetricsStatus;
}) => {
  if (reading.value === undefined) {
    return status === 'pending' ? (
      <Skeleton width={80} />
    ) : (
      <Unavailable reason={missingReason(status)} />
    );
  }
  return (
    <Box
      sx={{
        display: 'flex',
        flexWrap: 'wrap',
        columnGap: 1,
        rowGap: 0.5,
        alignItems: 'center',
        width: '100%',
      }}
    >
      <Box
        sx={{
          flex: '1 1 48px',
          height: 10,
          borderRadius: 0.5,
          bgcolor: 'action.selected',
          position: 'relative',
          overflow: 'hidden',
        }}
      >
        <Box
          sx={{
            position: 'absolute',
            inset: 0,
            width: `${(reading.share ?? 0) * 100}%`,
            bgcolor: color,
          }}
        />
      </Box>
      <Typography
        variant="body2"
        sx={{ fontFamily: 'monospace', whiteSpace: 'nowrap' }}
      >
        {reading.share === undefined
          ? format(reading.value)
          : copy.share(format(reading.value), formatShare(reading.share))}
      </Typography>
    </Box>
  );
};

/** Fits a value and its share, such as 967.7/s (100%), on one line. */
const SHARE_COLUMN_PX = 135;

const shareColumn = (
  id: 'size' | ShardLoad,
  header: string,
  tooltip: string,
  format: (value: number) => string,
  color: string
): MRT_ColumnDef<ShardTableRow> => ({
  accessorFn: (row) => row[id].value,
  id,
  header,
  Header: withTooltip(header, tooltip),
  size: SHARE_COLUMN_PX,
  grow: true,
  sortUndefined: 'last',
  Cell: ({ row: { original } }) => (
    <ShareCell
      reading={original[id]}
      format={format}
      color={
        id !== 'size' && original.hot.includes(id) ? 'warning.main' : color
      }
      status={original.status}
    />
  ),
});

/** Pixels per character of a monospace shard name, and room for the hot icon and padding. */
const NAME_CHAR_PX = 10;
const NAME_EXTRA_PX = 56;

/** The columns, the first wide enough for the longest shard name. */
export const shardColumns = (
  longestName: number
): MRT_ColumnDef<ShardTableRow>[] => [
  {
    accessorKey: 'name',
    header: copy.columns.shard,
    size: Math.max(120, longestName * NAME_CHAR_PX + NAME_EXTRA_PX),
    Cell: ({ row: { original } }) => {
      const [hot] = original.hot;
      return (
        <Stack direction="row" alignItems="center" gap={0.5} minWidth={0}>
          <Link
            component={RouterLink}
            to={original.path}
            underline="hover"
            noWrap
            title={original.name}
            sx={{ fontFamily: 'monospace', minWidth: 0 }}
          >
            {original.name}
          </Link>
          {hot && (
            <Tooltip title={copy.hot(copy.loads[hot])}>
              <LocalFireDepartmentIcon
                fontSize="small"
                color="warning"
                titleAccess={copy.hot(copy.loads[hot])}
                data-testid="om-shard-hot"
              />
            </Tooltip>
          )}
        </Stack>
      );
    },
  },
  shareColumn(
    'size',
    copy.columns.size,
    copy.tooltips.size,
    formatBytes,
    'charts.chart1'
  ),
  shareColumn(
    'writes',
    copy.columns.writes,
    copy.tooltips.writes,
    formatRate,
    'charts.chart4'
  ),
  shareColumn(
    'reads',
    copy.columns.reads,
    copy.tooltips.reads,
    formatRate,
    'charts.chart3'
  ),
];
