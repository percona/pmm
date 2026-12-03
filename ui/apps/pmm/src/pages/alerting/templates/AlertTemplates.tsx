import { FC, useMemo, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import { boxClasses } from '@mui/material/Box';
import AddOutlinedIcon from '@mui/icons-material/AddOutlined';
import FileDownloadOutlinedIcon from '@mui/icons-material/FileDownloadOutlined';
import FilterAltOffOutlinedIcon from '@mui/icons-material/FilterAltOffOutlined';
import {
  Table,
  useDetailsPaneNavigation,
  useNavigableRows,
  type MRT_RowSelectionState,
} from '@percona/peak-ui';
import { FilterSelect } from 'components/filter-select';
import { Page } from 'components/page';
import { useUser } from 'contexts/user';
import { useAlertTemplates } from 'hooks/api/useAlertTemplates';
import { useTableUrlState } from 'hooks/utils/useTableUrlState';
import { PMM_ALERTING_NEW_FROM_TEMPLATE_PATH } from 'lib/constants';
import type { Template } from 'types/alert-templates.types';
import {
  getTemplateExportFilename,
  toDuplicateYaml,
} from 'utils/alert-templates.utils';
import { copyToClipboardWithToast } from 'utils/clipboard.utils';
import { downloadTextFile } from 'utils/file.utils';
import { Messages } from './AlertTemplates.messages';
import {
  ALERT_TEMPLATES_COLUMN_PINNING,
  ALERT_TEMPLATES_TABLE_NAME,
  ALERT_TEMPLATES_URL_STATE_OPTIONS,
  DETAILS_PARAM,
  EDITOR_MODES,
  TEMPLATE_FILTERS,
  TemplateColumn,
} from './AlertTemplates.constants';
import { ALERT_TEMPLATES_COLUMNS } from './columns/AlertTemplates.columns';
import {
  TemplateRowActions,
  type TemplateActionHandlers,
} from './columns/cell-actions';
import { TemplateDetailsPane } from './details-pane';
import { Messages as DetailsMessages } from './details-pane/TemplateDetailsPane.messages';
import { TemplateEditorDialog, TemplateEditorMode } from './template-editor';
import { DeleteTemplateModal } from './modal-delete-template';
import { AlertTemplatesModalType } from './AlertTemplates.types';

export const AlertTemplates: FC = () => {
  const { user } = useUser();
  const canManage = !!user?.isPMMAdmin;
  const navigate = useNavigate();
  const { data, isLoading, isError } = useAlertTemplates({ reload: true });
  const [modal, setModal] = useState<AlertTemplatesModalType>(null);
  const [selected, setSelected] = useState<Template | null>(null);
  const [rowSelection, setRowSelection] = useState<MRT_RowSelectionState>({});
  const [searchParams, setSearchParams] = useSearchParams();

  const templates = useMemo(() => data?.templates ?? [], [data]);
  const { tableState, tableProps } = useTableUrlState({
    ...ALERT_TEMPLATES_URL_STATE_OPTIONS,
    additionalState: { rowSelection },
  });
  const { navigableRows, tableProps: navigableTableProps } =
    useNavigableRows<Template>({ data: templates, tableState });
  const { columnFilters, globalFilter } = tableProps.state;

  // The open template lives in the URL, so a shared link opens it, even when filters hide its row.
  const detailsName = searchParams.get(DETAILS_PARAM) ?? '';
  const detailsTemplate = templates.find((t) => t.name === detailsName);
  const setDetails = (name?: string) =>
    setSearchParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        if (name) {
          next.set(DETAILS_PARAM, name);
        } else {
          next.delete(DETAILS_PARAM);
        }
        return next;
      },
      { replace: true }
    );

  const navigation = useDetailsPaneNavigation<Template>({
    rows: navigableRows,
    selected: detailsTemplate,
    getRowId: (template) => template.name,
    onSelect: (template) => setDetails(template.name),
  });

  const selectedTemplates = templates.filter((t) => rowSelection[t.name]);
  const hasFilters = columnFilters.length > 0 || !!globalFilter;

  const getFilter = (id: TemplateColumn) =>
    String(columnFilters.find((filter) => filter.id === id)?.value ?? '');

  const setFilter = (id: TemplateColumn, value: string) =>
    tableProps.onColumnFiltersChange((filters) => [
      ...filters.filter((filter) => filter.id !== id),
      ...(value ? [{ id, value }] : []),
    ]);

  const clearFilters = () => {
    tableProps.onColumnFiltersChange([]);
    tableProps.onGlobalFilterChange('');
  };

  const openModal = (
    type: AlertTemplatesModalType,
    template: Template | null = null
  ) => {
    setSelected(template);
    setModal(type);
  };

  const closeModal = () => openModal(null);

  const editorMode = modal ? (EDITOR_MODES[modal] ?? null) : null;
  const editorYaml = useMemo(() => {
    if (modal === 'duplicate' && selected) {
      return toDuplicateYaml(
        selected,
        templates.map((t) => t.name)
      );
    }
    return modal === 'edit' && selected ? selected.yaml : '';
  }, [modal, selected, templates]);

  const download = (template: Template) =>
    downloadTextFile(getTemplateExportFilename(template), template.yaml);

  const handlers: TemplateActionHandlers = {
    onCreateRule: (template) =>
      navigate(
        `${PMM_ALERTING_NEW_FROM_TEMPLATE_PATH}?template=${encodeURIComponent(template.name)}`
      ),
    onView: (template) => setDetails(template.name),
    onDuplicate: (template) => openModal('duplicate', template),
    onCopy: (template) =>
      copyToClipboardWithToast(
        template.yaml,
        Messages.copy.success,
        Messages.copy.error
      ),
    onDownload: download,
    onEdit: (template) => openModal('edit', template),
    onDelete: (template) => openModal('delete', template),
  };

  if (isError && !data) {
    return (
      <Page title={Messages.title} fullWidth>
        <Alert severity="error" data-testid="alert-templates-load-error">
          {Messages.loadError}
        </Alert>
      </Page>
    );
  }

  return (
    <Page title={Messages.title} fullWidth>
      <Stack
        sx={{
          flex: 1,
          minHeight: 0,
          position: 'relative',
          // Clips the details pane, which slides in from below this area.
          overflow: 'hidden',
        }}
      >
        {detailsName && !isLoading && !detailsTemplate && (
          <Alert
            severity="warning"
            sx={{ mb: 2 }}
            onClose={() => setDetails()}
            data-testid="template-not-found"
          >
            {Messages.notFound(detailsName)}
          </Alert>
        )}
        <Table
          {...tableProps}
          tableInstanceRef={navigableTableProps.tableInstanceRef}
          tableName={ALERT_TEMPLATES_TABLE_NAME}
          columns={ALERT_TEMPLATES_COLUMNS}
          data={templates}
          state={{
            ...tableProps.state,
            isLoading,
            columnPinning: ALERT_TEMPLATES_COLUMN_PINNING,
            // The toolbar dropdowns set the column filters, so the filter row stays hidden.
            showColumnFilters: false,
            showGlobalFilter: true,
          }}
          getRowId={(row) => row.name}
          noDataMessage={Messages.empty}
          emptyFilterResultsMessage={Messages.emptyFiltered}
          enableGlobalFilter
          enableColumnFilters
          enableColumnActions={false}
          enableHiding={false}
          enableColumnPinning
          // Search is always open and filters live in the toolbar, so no toggle buttons.
          // MRT falls back to its default buttons for null, hence the empty fragment.
          renderToolbarInternalActions={() => <></>}
          enableRowSelection
          onRowSelectionChange={setRowSelection}
          enableRowHoverAction
          rowHoverAction={(row) => setDetails(row.original.name)}
          enableRowActions
          positionActionsColumn="last"
          displayColumnDefOptions={{
            'mrt-row-actions': {
              header: Messages.columns.actions,
              // undefined renders the header text; peak-ui hides it by default
              Header: undefined,
              size: 100,
              grow: false,
              muiTableBodyCellProps: { align: 'center' },
              muiTableHeadCellProps: {
                align: 'center',
                sx: {
                  pb: '0.6rem',
                  '& .Mui-TableHeadCell-Content-Labels': {
                    flex: 1,
                    justifyContent: 'center',
                  },
                },
              },
            },
          }}
          renderRowActions={({ row }) => (
            // Keeps clicks on the actions from also opening the details pane.
            <Stack onClick={(event) => event.stopPropagation()}>
              <TemplateRowActions
                template={row.original}
                canManage={canManage}
                {...handlers}
              />
            </Stack>
          )}
          positionToolbarAlertBanner="none"
          muiTopToolbarProps={{
            sx: {
              [`& > .${boxClasses.root}`]: {
                alignItems: 'center',
                flexDirection: 'row-reverse',
              },
            },
          }}
          renderTopToolbarCustomActions={() => (
            <Stack
              gap={2}
              flex={1}
              direction="row"
              alignItems="center"
              justifyContent="space-between"
              flexWrap="wrap"
            >
              <Stack
                direction="row"
                gap={2}
                alignItems="center"
                flexWrap="wrap"
              >
                {TEMPLATE_FILTERS.map(({ id, label, options }) => (
                  <FilterSelect
                    key={id}
                    id={`templates-${id}`}
                    label={label}
                    allLabel={Messages.filters.all}
                    options={options}
                    value={getFilter(id)}
                    onChange={(value) => setFilter(id, value)}
                  />
                ))}
                <Tooltip title={Messages.filters.clear} arrow>
                  <span>
                    <IconButton
                      aria-label={Messages.filters.clear}
                      data-testid="clear-template-filters"
                      disabled={!hasFilters}
                      onClick={clearFilters}
                    >
                      <FilterAltOffOutlinedIcon />
                    </IconButton>
                  </span>
                </Tooltip>
              </Stack>
              <Stack direction="row" gap={2} alignItems="center">
                {selectedTemplates.length > 0 && (
                  <Button
                    variant="outlined"
                    startIcon={<FileDownloadOutlinedIcon />}
                    data-testid="export-selected-templates"
                    onClick={() => selectedTemplates.forEach(download)}
                  >
                    {Messages.actions.export}
                  </Button>
                )}
                {canManage && (
                  <Button
                    variant="contained"
                    startIcon={<AddOutlinedIcon />}
                    data-testid="add-alert-template"
                    onClick={() => openModal('create')}
                  >
                    {Messages.addButton}
                  </Button>
                )}
              </Stack>
            </Stack>
          )}
        />
        <TemplateDetailsPane
          template={detailsTemplate}
          onClose={() => setDetails()}
          navigation={navigation}
          onCopyLink={() =>
            copyToClipboardWithToast(
              window.location.href,
              DetailsMessages.copyLink.success,
              DetailsMessages.copyLink.error
            )
          }
          onCreateRule={handlers.onCreateRule}
          onDuplicate={canManage ? handlers.onDuplicate : undefined}
          onDownload={download}
        />
      </Stack>
      <TemplateEditorDialog
        open={editorMode !== null}
        mode={editorMode ?? TemplateEditorMode.CREATE}
        initialYaml={editorYaml}
        template={modal === 'edit' ? (selected ?? undefined) : undefined}
        onClose={closeModal}
      />
      <DeleteTemplateModal
        open={modal === 'delete'}
        template={selected}
        onClose={closeModal}
      />
    </Page>
  );
};

export default AlertTemplates;
