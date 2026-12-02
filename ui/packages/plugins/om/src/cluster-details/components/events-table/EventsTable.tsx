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
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import BackupOutlinedIcon from '@mui/icons-material/BackupOutlined';
import NotificationsNoneOutlinedIcon from '@mui/icons-material/NotificationsNoneOutlined';
import PlayCircleOutlineIcon from '@mui/icons-material/PlayCircleOutline';
import SwapHorizIcon from '@mui/icons-material/SwapHoriz';
import { Table } from '@percona/peak-ui';
import type { MRT_ColumnDef } from 'material-react-table';
import { Age } from '../../../components/Age';
import { useTableUrlState } from '../../../useTableUrlState';
import { Messages } from '../../ClusterDetails.messages';
import type { ClusterEvent, EventCategory } from '../../ClusterDetails.types';

const { events: copy } = Messages;

const CATEGORY_ICON: Record<EventCategory, ReactElement> = {
  alert: <NotificationsNoneOutlinedIcon fontSize="small" />,
  operation: <PlayCircleOutlineIcon fontSize="small" />,
  stateChange: <SwapHorizIcon fontSize="small" />,
  backup: <BackupOutlinedIcon fontSize="small" />,
};

const CATEGORY_COLOR: Record<EventCategory, string> = {
  alert: 'text.secondary',
  operation: 'info.main',
  stateChange: 'warning.main',
  backup: 'success.main',
};

const COLUMNS: MRT_ColumnDef<ClusterEvent>[] = [
  {
    accessorFn: (event) => Date.parse(event.at),
    id: 'at',
    header: copy.columns.time,
    size: 120,
    Cell: ({ row: { original } }) => <Age value={original.at} />,
  },
  {
    accessorKey: 'category',
    header: copy.columns.category,
    size: 150,
    Cell: ({ row: { original } }) => (
      <Stack
        direction="row"
        alignItems="center"
        gap={0.75}
        sx={{ color: CATEGORY_COLOR[original.category] }}
      >
        {CATEGORY_ICON[original.category]}
        <span>{copy.categories[original.category]}</span>
      </Stack>
    ),
  },
  { accessorKey: 'entity', header: copy.columns.entity, size: 160 },
  { accessorKey: 'text', header: copy.columns.event, size: 320 },
  { accessorKey: 'source', header: copy.columns.source, size: 120 },
];

const URL_STATE = {
  paramPrefix: 'events',
  defaults: {
    sorting: [{ id: 'at', desc: true }],
    pagination: { pageIndex: 0, pageSize: 10 },
  },
  sync: { filters: false, globalFilter: false },
};

export const EventsTable = ({ events }: { events: ClusterEvent[] }) => {
  const tableProps = useTableUrlState(URL_STATE);
  return (
    <Paper variant="outlined" sx={{ p: 2 }} data-testid="om-events">
      <Stack direction="row" alignItems="baseline" gap={1.5} sx={{ mb: 2 }}>
        <Typography variant="h6" component="h2">
          {copy.title}
        </Typography>
        <Typography variant="body2" color="text.secondary">
          {copy.summary(events.length)}
        </Typography>
      </Stack>
      <Table
        {...tableProps}
        tableName="om-cluster-events"
        columns={COLUMNS}
        data={events}
        noDataMessage={copy.empty}
        getRowId={(event) => event.id}
        enableTopToolbar={false}
        enableColumnActions={false}
        enableColumnFilters={false}
        enableGlobalFilter={false}
        enableHiding={false}
        initialState={{ density: 'compact' }}
      />
    </Paper>
  );
};
