import Link from '@mui/material/Link';
import { Chip } from '@percona/peak-ui';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import type { MRT_ColumnDef } from 'material-react-table';
import { Link as RouterLink } from 'react-router-dom';
import type { Investigation } from 'types/assistant.types';
import { formatTime } from 'webmcp/assistant/blocks/blocks.utils';
import { Messages as InvestigationMessages } from 'webmcp/assistant/investigations/investigations.messages';
import { StatusChip } from 'webmcp/assistant/investigations/StatusChip';
import { TicketName } from 'webmcp/assistant/investigations/TicketName';
import { Messages } from './InvestigationsPage.messages';

export const TABLE_NAME = 'assistant-investigations';
export const PAGE_SIZE = 25;

const { columns, statuses } = InvestigationMessages;

export const getColumns = (
  timezone: string
): MRT_ColumnDef<Investigation>[] => [
  {
    accessorKey: 'title',
    header: columns.title,
    size: 300,
    enableColumnFilter: false,
    Cell: ({ row: { original } }) => (
      <Link
        component={RouterLink}
        to={`${INVESTIGATIONS_PATH}/${original.investigationId}`}
      >
        {original.title}
      </Link>
    ),
  },
  {
    accessorKey: 'status',
    header: columns.status,
    size: 110,
    Cell: ({ row: { original } }) => <StatusChip status={original.status} />,
    filterVariant: 'select',
    filterSelectOptions: Object.entries(statuses).map(([value, label]) => ({
      value,
      label,
    })),
  },
  {
    accessorKey: 'serviceNames',
    header: columns.services,
    size: 220,
    enableColumnFilter: false,
    Cell: ({ row: { original } }) =>
      original.serviceNames.map((name) => (
        <Chip key={name} size="small" label={name} sx={{ mr: 0.5, my: 0.25 }} />
      )),
  },
  {
    accessorKey: 'ticketId',
    header: columns.ticket,
    size: 140,
    enableColumnFilter: false,
    Cell: ({ row: { original } }) => <TicketName {...original} />,
  },
  {
    accessorKey: 'author',
    header: columns.author,
    size: 160,
    Cell: ({ row: { original } }) =>
      original.isAuthor ? Messages.you(original.author) : original.author,
    filterVariant: 'select',
    filterSelectOptions: [
      { value: 'mine', label: Messages.mine },
      { value: 'shared', label: Messages.shared },
    ],
  },
  {
    accessorKey: 'updatedAt',
    header: columns.updated,
    size: 130,
    enableColumnFilter: false,
    Cell: ({ row: { original } }) =>
      formatTime(original.updatedAt, timezone, new Date()),
  },
];
