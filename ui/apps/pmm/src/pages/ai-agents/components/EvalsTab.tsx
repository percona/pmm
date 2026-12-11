import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { useEvalState } from 'hooks/api/useAiGovernance';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import type { FC } from 'react';
import type { RecallSample, SqlScore } from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import { formatTime, recallColor, scoreColor } from '../aiAgents.utils';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const SQL_COLUMNS: MRT_ColumnDef<SqlScore>[] = [
  { accessorKey: 'agent', header: Messages.evals.columns.agent, size: 140 },
  {
    accessorKey: 'promptVersion',
    header: Messages.evals.columns.promptVersion,
    size: 112,
  },
  { accessorKey: 'tool', header: Messages.evals.columns.tool, size: 170 },
  {
    accessorKey: 'queryid',
    header: Messages.evals.columns.queryid,
    size: 196,
    Cell: ({ row: { original } }) => (
      <Typography variant="body2" sx={{ fontVariantNumeric: 'tabular-nums' }}>
        {original.queryid}
      </Typography>
    ),
  },
  {
    accessorKey: 'score',
    header: Messages.evals.columns.score,
    size: 100,
    enableGlobalFilter: false,
    Cell: ({ row: { original } }) => (
      <Chip
        size="small"
        color={scoreColor(original.score)}
        label={original.score}
        data-testid={`ai-eval-score-${original.agent}-${original.queryid}`}
      />
    ),
  },
  {
    accessorKey: 'meanMs',
    header: Messages.evals.columns.meanMs,
    size: 128,
    enableGlobalFilter: false,
  },
  {
    accessorKey: 'calls',
    header: Messages.evals.columns.calls,
    size: 76,
    enableGlobalFilter: false,
  },
  {
    id: 'reasons',
    accessorFn: ({ reasons }) => reasons.join('; '),
    header: Messages.evals.columns.reasons,
    size: 120,
    grow: true,
    Cell: ({ cell }) => (
      <Typography variant="body2" color="text.secondary">
        {cell.getValue<string>() || Messages.evals.noReasons}
      </Typography>
    ),
  },
];

const RecallSummary: FC<{ recall: RecallSample | null }> = ({ recall }) =>
  recall ? (
    <Stack sx={{ gap: 0.5 }}>
      <Typography
        variant="h4"
        sx={(theme) => {
          const tone = recallColor(recall.recallAt10);
          return {
            color:
              tone === 'default'
                ? 'text.primary'
                : theme.palette[tone][
                    theme.palette.mode === 'light' ? 'dark' : 'light'
                  ],
          };
        }}
        data-testid="ai-eval-recall"
      >
        {Messages.evals.recallValue(recall.recallAt10)}
      </Typography>
      <Typography variant="body2">
        {Messages.evals.recallDetails(
          recall.efSearch,
          recall.indexPresent,
          recall.questions,
          formatTime(recall.ts)
        )}
      </Typography>
    </Stack>
  ) : (
    <Typography variant="body2" color="text.secondary">
      {Messages.evals.recallEmpty}
    </Typography>
  );

export const EvalsTab: FC = () => {
  const { data, isLoading, error } = useEvalState();
  const { tableProps } = useTableUrlState({ paramPrefix: 'evals' });

  return (
    <Stack sx={{ gap: 3 }}>
      {error && <GovernanceErrorAlert error={error} />}
      <Box component="section">
        <Typography variant="h5" component="h2">
          {Messages.evals.sqlTitle}
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
          {Messages.evals.sqlStatus(data?.sqlEvalStatus ?? '')}
        </Typography>
        <Table
          {...tableProps}
          state={{ ...tableProps.state, isLoading }}
          tableName="ai-agents-sql-evals"
          columns={SQL_COLUMNS}
          data={data?.sql ?? []}
          getRowId={({ agent, tool, promptVersion, queryid }) =>
            [agent, tool, promptVersion, queryid].join('|')
          }
          noDataMessage={Messages.evals.sqlEmpty}
          enableColumnActions={false}
          layoutMode="grid"
        />
      </Box>
      <Box component="section">
        <Typography variant="h5" component="h2">
          {Messages.evals.recallTitle}
        </Typography>
        <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
          {Messages.evals.recallStatus(data?.recallEvalStatus ?? '')}
        </Typography>
        {data && <RecallSummary recall={data.recall} />}
      </Box>
    </Stack>
  );
};
