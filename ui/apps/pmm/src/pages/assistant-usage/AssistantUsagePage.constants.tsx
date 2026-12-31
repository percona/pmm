import Typography from '@mui/material/Typography';
import type { MRT_ColumnDef } from '@percona/peak-ui';
import type { TokenUsage } from 'types/assistant.types';
import { formatCost, formatCount } from 'webmcp/assistant/usage/usage.utils';
import { Messages } from './AssistantUsagePage.messages';
import { tokensOf } from './AssistantUsagePage.utils';

export const DAYS_PARAM = 'days';
export const DAY_RANGES = [7, 30, 90] as const;
export const DEFAULT_DAYS = 30;

export interface UsageRow {
  id: string;
  name: string;
  usage: TokenUsage;
}

const { columns } = Messages;

const numberColumn = (
  id: string,
  header: string,
  value: (usage: TokenUsage) => number
): MRT_ColumnDef<UsageRow> => ({
  id,
  header,
  accessorFn: ({ usage }) => value(usage),
  Cell: ({ row: { original } }) => formatCount(value(original.usage)),
  size: 120,
  enableGlobalFilter: false,
  muiTableHeadCellProps: { align: 'right' },
  muiTableBodyCellProps: { align: 'right' },
});

const NUMBER_COLUMNS = [
  numberColumn('tokens', columns.tokens, tokensOf),
  numberColumn('input', columns.input, ({ inputTokens }) => inputTokens),
  numberColumn('cached', columns.cached, ({ cachedTokens }) => cachedTokens),
  numberColumn('output', columns.output, ({ outputTokens }) => outputTokens),
  numberColumn('requests', columns.requests, ({ requests }) => requests),
];

const COST_COLUMN: MRT_ColumnDef<UsageRow> = {
  id: 'cost',
  header: columns.cost,
  accessorFn: ({ usage }) => usage.cost,
  Cell: ({
    row: {
      original: {
        usage: { cost, requestsWithoutCost },
      },
    },
  }) =>
    cost === undefined ? (
      Messages.unknown
    ) : (
      <div>
        {formatCost(cost)}
        {requestsWithoutCost > 0 && (
          <Typography
            variant="caption"
            color="text.secondary"
            component="p"
            title={Messages.costUnknown(
              requestsWithoutCost,
              formatCount(requestsWithoutCost)
            )}
          >
            {Messages.costUnknownShort(formatCount(requestsWithoutCost))}
          </Typography>
        )}
      </div>
    ),
  size: 130,
  sortUndefined: 'last',
  enableGlobalFilter: false,
  muiTableHeadCellProps: { align: 'right' },
  muiTableBodyCellProps: { align: 'right' },
};

const getColumns = (nameHeader: string): MRT_ColumnDef<UsageRow>[] => [
  { accessorKey: 'name', header: nameHeader, size: 200 },
  ...NUMBER_COLUMNS,
  COST_COLUMN,
];

export const USER_COLUMNS = getColumns(columns.user);
export const MODEL_COLUMNS = getColumns(columns.model);
