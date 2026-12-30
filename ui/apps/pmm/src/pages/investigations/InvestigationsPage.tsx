import ArrowBack from '@mui/icons-material/ArrowBack';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Table } from '@percona/peak-ui';
import { Page } from 'components/page';
import { useInvestigations } from 'hooks/api/useAssistant';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import { useTimezone } from 'hooks/utils/useTimezone';
import { ASSISTANT_PATH } from 'lib/constants';
import { DEFAULT_TABLE_OPTIONS } from 'lib/table.constants';
import { type FC, useMemo } from 'react';
import { Link } from 'react-router-dom';
import { Messages as InvestigationMessages } from 'webmcp/assistant/investigations/investigations.messages';
import { LoadError } from 'webmcp/assistant/LoadError';
import {
  getColumns,
  PAGE_SIZE,
  TABLE_NAME,
} from './InvestigationsPage.constants';
import { Messages } from './InvestigationsPage.messages';
import { toSearchParams } from './InvestigationsPage.utils';

export const InvestigationsPage: FC = () => {
  const timezone = useTimezone();
  const columns = useMemo(() => getColumns(timezone), [timezone]);
  const { tableProps } = useTableUrlState({
    defaults: { pagination: { pageIndex: 0, pageSize: PAGE_SIZE } },
    initialShowColumnFilters: true,
  });
  const params = toSearchParams(tableProps.state);
  const { data, error, isPending, isFetching, refetch } =
    useInvestigations(params);

  // PMM Server filters, and the page that was open can be past the end of the result.
  const toFirstPage = () =>
    tableProps.onPaginationChange((pagination) => ({
      ...pagination,
      pageIndex: 0,
    }));

  return (
    <Page
      title={Messages.title}
      maxWidth="full"
      topBar={
        <Button
          component={Link}
          to={ASSISTANT_PATH}
          size="small"
          startIcon={<ArrowBack />}
          sx={{ alignSelf: 'flex-start' }}
        >
          {Messages.back}
        </Button>
      }
    >
      <Stack gap={2}>
        <Typography>{Messages.description}</Typography>
        {error ? (
          <LoadError
            message={InvestigationMessages.failed}
            onRetry={() => void refetch()}
          />
        ) : (
          <Table
            {...DEFAULT_TABLE_OPTIONS}
            {...tableProps}
            state={{
              ...tableProps.state,
              isLoading: isPending,
              showProgressBars: isFetching,
            }}
            onColumnFiltersChange={(updater) => {
              tableProps.onColumnFiltersChange(updater);
              toFirstPage();
            }}
            onGlobalFilterChange={(updater) => {
              tableProps.onGlobalFilterChange(updater);
              toFirstPage();
            }}
            tableName={TABLE_NAME}
            columns={columns}
            data={data?.investigations ?? []}
            rowCount={data?.totalItems ?? 0}
            getRowId={({ investigationId }) => investigationId}
            manualFiltering
            manualPagination
            enablePagination
            // The last changed always come first.
            enableSorting={false}
            noDataMessage={
              params.search || params.scope || params.status
                ? Messages.nothingFound
                : Messages.empty
            }
          />
        )}
      </Stack>
    </Page>
  );
};
