import ContentCopyOutlinedIcon from '@mui/icons-material/ContentCopyOutlined';
import FileDownloadOutlinedIcon from '@mui/icons-material/FileDownloadOutlined';
import FilterAltOffOutlinedIcon from '@mui/icons-material/FilterAltOffOutlined';
import MoreVertIcon from '@mui/icons-material/MoreVert';
import RefreshOutlinedIcon from '@mui/icons-material/RefreshOutlined';
import ReplayOutlinedIcon from '@mui/icons-material/ReplayOutlined';
import VisibilityOutlinedIcon from '@mui/icons-material/VisibilityOutlined';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import { paperClasses } from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { Table } from '@percona/peak-ui';
import { Page } from 'components/page';
import {
  useAdvisorSchedules,
  useFetchRunInsights,
  useRuns,
  useStartAdvisorChecks,
} from 'hooks/api/useAdvisors';
import {
  type MRT_PaginationState,
  type MRT_Updater,
} from 'material-react-table';
import { enqueueSnackbar } from 'notistack';
import { useCopyWithToast } from 'hooks/utils/useCopyWithToast';
import { type FC, useEffect, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  AdvisorCheckResultStatus,
  type AdvisorCheckTriggeredBy,
  type AdvisorRun,
} from 'types/advisors.types';
import { OrgRole } from 'types/user.types';
import { getRunsColumns } from './AdvisorRuns.constants';
import { exportRunInsightsToCsv } from './AdvisorRuns.export';
import { TRIGGERED_BY_FILTER_OPTIONS } from './AdvisorRuns.filters';
import { Messages } from './AdvisorRuns.messages';
import { ACTIVE_RUN_POLL_INTERVAL_MS, isRunning } from './AdvisorRuns.utils';

const DEFAULT_PAGE_SIZE = 50;

interface ActionMenuState {
  anchorEl: HTMLElement;
  run: AdvisorRun;
}

const AdvisorRuns: FC = () => {
  const copyWithToast = useCopyWithToast();
  const [searchParams, setSearchParams] = useSearchParams();
  const navigate = useNavigate();
  const [actionMenu, setActionMenu] = useState<ActionMenuState | null>(null);

  // the query string is the single source of truth, so links reproduce the view
  const triggeredBy = searchParams.get('triggeredBy') || '';
  const scheduleId = searchParams.get('scheduleId') || '';
  const runId = searchParams.get('runId') || '';
  const pagination: MRT_PaginationState = {
    pageIndex: Math.max(0, (Number(searchParams.get('page')) || 1) - 1),
    pageSize: Number(searchParams.get('pageSize')) || DEFAULT_PAGE_SIZE,
  };

  // local mirror of the run-id URL param, committed on blur/Enter so typing
  // does not refetch on every keystroke
  const [runIdInput, setRunIdInput] = useState(runId);
  useEffect(() => {
    setRunIdInput(runId);
  }, [runId]);

  const patchParams = (
    mutate: (params: URLSearchParams) => void,
    { resetPage = true }: { resetPage?: boolean } = {}
  ) => {
    const next = new URLSearchParams(searchParams);
    mutate(next);
    if (resetPage) {
      next.delete('page');
    }
    setSearchParams(next, { replace: true });
  };

  const handlePaginationChange = (
    updater: MRT_Updater<MRT_PaginationState>
  ) => {
    const nextPagination =
      typeof updater === 'function' ? updater(pagination) : updater;
    patchParams(
      (p) => {
        p.set('page', String(nextPagination.pageIndex + 1));
        p.set('pageSize', String(nextPagination.pageSize));
      },
      { resetPage: false }
    );
  };

  const handleClearFilters = () => {
    const next = new URLSearchParams();
    const pageSize = searchParams.get('pageSize');
    if (pageSize) {
      next.set('pageSize', pageSize);
    }
    setSearchParams(next, { replace: true });
  };

  const commitRunIdInput = () => {
    const trimmed = runIdInput.trim();
    if (trimmed !== runId) {
      patchParams((p) => {
        if (trimmed) {
          p.set('runId', trimmed);
        } else {
          p.delete('runId');
        }
      });
    }
  };

  const { data, isLoading, isFetching, refetch } = useRuns(
    {
      pageIndex: pagination.pageIndex,
      pageSize: pagination.pageSize,
      runId: runId || undefined,
      triggeredBy: (triggeredBy as AdvisorCheckTriggeredBy) || undefined,
      scheduleId: scheduleId || undefined,
    },
    {
      // follow the progress of a run in flight until it finishes
      refetchInterval: (query) =>
        query.state.data?.results.some(isRunning)
          ? ACTIVE_RUN_POLL_INTERVAL_MS
          : false,
    }
  );
  const { mutate: startChecks, isPending: isStarting } =
    useStartAdvisorChecks();
  const fetchRunInsights = useFetchRunInsights();
  const { data: schedules } = useAdvisorSchedules();
  // a remembered or linked filter can name a schedule deleted since
  const scheduleMissing =
    !!scheduleId &&
    !!schedules &&
    !schedules.some((s) => s.scheduleId === scheduleId);

  const columns = useMemo(() => getRunsColumns(), []);

  const openInsights = (run: AdvisorRun) =>
    navigate(`/advisors/insights?runId=${encodeURIComponent(run.id)}`);

  // repeats the run's scope; a request during another run is rejected and the
  // error shown like any other
  const runAgain = (run: AdvisorRun) =>
    startChecks(
      { names: run.checkNames, serviceIds: run.serviceIds },
      {
        onSuccess: () => {
          enqueueSnackbar(Messages.success.checksStarted, {
            variant: 'success',
          });
          void refetch();
        },
      }
    );

  const copyRunId = async (run: AdvisorRun) => {
    await copyWithToast(run.id, Messages.success.runIdCopied);
  };

  const exportInsights = async (run: AdvisorRun, failedOnly: boolean) => {
    const { results } = await fetchRunInsights(
      run.id,
      failedOnly ? AdvisorCheckResultStatus.failed : undefined
    );
    if (!results.length) {
      enqueueSnackbar(
        failedOnly
          ? Messages.info.noFailedInsightsToExport
          : Messages.info.noInsightsToExport,
        { variant: 'info' }
      );
      return;
    }
    exportRunInsightsToCsv(run, results, failedOnly);
  };

  return (
    <Page
      title={Messages.title}
      maxWidth="full"
      fillViewport
      footer={null}
      roles={[OrgRole.Editor, OrgRole.Admin]}
    >
      <Stack
        gap={2}
        sx={{
          flex: 1,
          minHeight: 0,
          // the table fills the height and scrolls internally, not the page
          [`& > .${paperClasses.root}`]: {
            flex: 1,
            display: 'flex',
            flexDirection: 'column',
            minHeight: 0,
            overflow: 'hidden',
          },
        }}
      >
        <Typography variant="body2">{Messages.description}</Typography>

        <Stack direction="row" gap={2} alignItems="center" flexWrap="wrap">
          <TextField
            select
            size="small"
            label={Messages.filters.triggeredBy}
            value={triggeredBy || Messages.filters.all}
            onChange={(e) =>
              patchParams((p) => {
                if (e.target.value === Messages.filters.all) {
                  p.delete('triggeredBy');
                } else {
                  p.set('triggeredBy', e.target.value);
                }
              })
            }
            sx={{ minWidth: 180 }}
            data-testid="triggeredBy-filter"
          >
            <MenuItem value={Messages.filters.all}>
              {Messages.filters.all}
            </MenuItem>
            {TRIGGERED_BY_FILTER_OPTIONS.map((option) => (
              <MenuItem key={option.value} value={option.value}>
                {option.label}
              </MenuItem>
            ))}
          </TextField>
          <TextField
            select
            size="small"
            // deterministic id: React's useId default breaks jsdom selector matching
            id="schedule-filter-select"
            label={Messages.filters.schedule}
            // the option list loads separately; until then the select shows All
            value={scheduleId && schedules ? scheduleId : Messages.filters.all}
            onChange={(e) =>
              patchParams((p) => {
                if (e.target.value === Messages.filters.all) {
                  p.delete('scheduleId');
                } else {
                  p.set('scheduleId', e.target.value);
                }
              })
            }
            sx={{ minWidth: 200 }}
            data-testid="schedule-filter"
          >
            <MenuItem value={Messages.filters.all}>
              {Messages.filters.all}
            </MenuItem>
            {(schedules ?? []).map((schedule) => (
              <MenuItem key={schedule.scheduleId} value={schedule.scheduleId}>
                {schedule.name}
              </MenuItem>
            ))}
            {scheduleMissing && (
              <MenuItem value={scheduleId}>
                {Messages.filters.deletedSchedule}
              </MenuItem>
            )}
          </TextField>
          <TextField
            size="small"
            label={Messages.filters.runId}
            value={runIdInput}
            onChange={(e) => setRunIdInput(e.target.value)}
            onBlur={commitRunIdInput}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                commitRunIdInput();
              }
            }}
            sx={{ minWidth: 260 }}
            data-testid="run-id-filter"
          />

          <Stack direction="row" gap={0.5} sx={{ alignSelf: 'center' }}>
            <Tooltip title={Messages.filters.clear} arrow>
              <Box component="span">
                <IconButton
                  onClick={handleClearFilters}
                  disabled={!triggeredBy && !scheduleId && !runId}
                  aria-label={Messages.filters.clear}
                  data-testid="clear-run-filters"
                >
                  <FilterAltOffOutlinedIcon />
                </IconButton>
              </Box>
            </Tooltip>
            <Tooltip title={Messages.filters.refreshTooltip} arrow>
              <IconButton
                onClick={() => void refetch()}
                aria-label={Messages.filters.refresh}
                data-testid="refresh-runs"
              >
                <RefreshOutlinedIcon />
              </IconButton>
            </Tooltip>
          </Stack>
        </Stack>

        <Table
          tableName="advisor-runs-table"
          columns={columns}
          data={data?.results ?? []}
          rowCount={data?.totalItems ?? 0}
          noDataMessage={Messages.noData}
          noDataAlertProps={{ sx: { justifyContent: 'center' } }}
          manualPagination
          enablePagination
          enableTopToolbar={false}
          enableGlobalFilter={false}
          enableColumnFilters={false}
          enableColumnActions={false}
          enableHiding={false}
          enableStickyHeader
          state={{
            pagination,
            isLoading,
            showProgressBars: isFetching && !isLoading,
          }}
          onPaginationChange={handlePaginationChange}
          enableRowActions
          positionActionsColumn="last"
          displayColumnDefOptions={{
            'mrt-row-actions': {
              header: Messages.columns.actions,
              size: 70,
              grow: false,
            },
          }}
          // The API takes no sort param, so sorting would only reorder one page
          enableSorting={false}
          muiTableBodyRowProps={({ row }) => ({
            onDoubleClick: () => openInsights(row.original),
            sx: { cursor: 'pointer' },
          })}
          renderRowActions={({ row }) => (
            <IconButton
              size="small"
              aria-label={Messages.actions.more}
              onClick={(e) =>
                setActionMenu({ anchorEl: e.currentTarget, run: row.original })
              }
              data-testid={`run-${row.original.id}-actions`}
            >
              <MoreVertIcon fontSize="small" />
            </IconButton>
          )}
        />
      </Stack>

      <Menu
        open={!!actionMenu}
        anchorEl={actionMenu?.anchorEl}
        onClose={() => setActionMenu(null)}
      >
        <MenuItem
          onClick={() => {
            if (actionMenu) {
              openInsights(actionMenu.run);
            }
            setActionMenu(null);
          }}
          data-testid="action-view-run-insights"
        >
          <ListItemIcon>
            <VisibilityOutlinedIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.actions.viewInsights}</ListItemText>
        </MenuItem>
        <MenuItem
          onClick={() => {
            if (actionMenu) {
              // the API client already reports a failed request
              exportInsights(actionMenu.run, false).catch(() => undefined);
            }
            setActionMenu(null);
          }}
          data-testid="action-export-all-insights"
        >
          <ListItemIcon>
            <FileDownloadOutlinedIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.actions.exportAll}</ListItemText>
        </MenuItem>
        <MenuItem
          onClick={() => {
            if (actionMenu) {
              exportInsights(actionMenu.run, true).catch(() => undefined);
            }
            setActionMenu(null);
          }}
          data-testid="action-export-failed-insights"
        >
          <ListItemIcon>
            <FileDownloadOutlinedIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.actions.exportFailed}</ListItemText>
        </MenuItem>
        <MenuItem
          disabled={isStarting}
          onClick={() => {
            if (actionMenu) {
              runAgain(actionMenu.run);
            }
            setActionMenu(null);
          }}
          data-testid="action-run-again"
        >
          <ListItemIcon>
            <ReplayOutlinedIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.actions.runAgain}</ListItemText>
        </MenuItem>
        <MenuItem
          onClick={() => {
            if (actionMenu) {
              void copyRunId(actionMenu.run);
            }
            setActionMenu(null);
          }}
          data-testid="action-copy-run-id"
        >
          <ListItemIcon>
            <ContentCopyOutlinedIcon fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.actions.copyRunId}</ListItemText>
        </MenuItem>
      </Menu>
    </Page>
  );
};

export default AdvisorRuns;
