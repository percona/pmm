import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import AdvisorInsights from './AdvisorInsights';
import { Messages } from './AdvisorInsights.messages';
import * as advisorsApi from 'api/advisors';
import {
  wrapWithQueryProvider,
  wrapWithRouter,
  wrapWithSnackbarProvider,
  wrapWithUserProvider,
} from 'utils/testUtils';
import {
  AdvisorCheck,
  AdvisorCheckResultStatus,
  AdvisorCheckTriggeredBy,
  AdvisorTechnology,
  AdvisorRunStatus,
  Insight,
} from 'types/advisors.types';
import { Severity } from 'types/severity.types';
import { format } from 'date-fns';
import { TIME_FORMAT } from 'lib/constants';

vi.mock('api/advisors');

const TEST_CHECKS: AdvisorCheck[] = [
  {
    name: 'mysql_version_check',
    enabled: true,
    summary: 'MySQL version check',
    description: '',
    technology: AdvisorTechnology.mysql,
    category: 'Configuration',
    userDefined: false,
  },
  {
    name: 'postgresql_super_role',
    enabled: false,
    summary: 'PostgreSQL super role',
    description: '',
    technology: AdvisorTechnology.postgresql,
    category: 'Configuration',
    userDefined: false,
  },
];

const CHECKED_AT = '2026-07-05T10:00:00Z';

const TEST_ITEM: Insight = {
  id: 'result-1',
  checkName: 'mysql_version_check',
  category: 'Configuration',
  serviceId: 'service-1',
  serviceName: 'mysql-prod',
  serviceType: 'mysql',
  nodeId: 'node-1',
  nodeName: 'node-1',
  status: AdvisorCheckResultStatus.failed,
  summary: 'MySQL is outdated',
  description: 'Newer version of MySQL is available',
  readMoreUrl: 'https://percona.com',
  severity: Severity.warning,
  labels: {},
  checkedAt: CHECKED_AT,
  runId: 'run-1',
  triggeredBy: AdvisorCheckTriggeredBy.user,
  outcome: 'Installed version: 5.7.30',
  environment: 'prod',
  cluster: 'mysql-cluster',
  replicationSet: 'rs1',
  region: '',
  az: '',
};

const POSTGRESQL_ITEM: Insight = {
  ...TEST_ITEM,
  id: 'result-2',
  checkName: 'postgresql_super_role',
  serviceId: 'service-2',
  serviceName: 'postgresql-prod',
  serviceType: 'postgresql',
  summary: 'PostgreSQL super role detected',
  description: 'A user has the SUPER role',
  severity: Severity.error,
  // recorded before run grouping existed
  runId: '',
};

// a check the run in progress has not executed yet
const PENDING_ITEM: Insight = {
  ...TEST_ITEM,
  id: 'result-3',
  status: AdvisorCheckResultStatus.pending,
  summary: 'MySQL version check',
  severity: Severity.unspecified,
  checkedAt: null,
  outcome: '',
};

// same checks fixture, with one check turned off for a single service
const withDisabledService = (
  checkName: string,
  serviceId: string
): AdvisorCheck[] =>
  TEST_CHECKS.map((check) =>
    check.name === checkName
      ? { ...check, disabledServiceIds: [serviceId] }
      : check
  );

const renderComponent = (initialEntry = '/advisors/insights') =>
  render(
    wrapWithQueryProvider(
      wrapWithSnackbarProvider(
        wrapWithUserProvider(
          wrapWithRouter(<AdvisorInsights />, {
            initialEntries: [initialEntry],
          })
        )
      )
    )
  );

const waitForRows = async () => {
  await waitFor(() =>
    expect(screen.getByText('MySQL is outdated')).toBeInTheDocument()
  );
};

describe('AdvisorInsights', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(advisorsApi.listAdvisorChecks).mockResolvedValue(TEST_CHECKS);
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: 250,
      totalPages: 3,
      results: [TEST_ITEM, POSTGRESQL_ITEM],
    });
    vi.mocked(advisorsApi.startAdvisorChecks).mockResolvedValue('run-123');
    vi.mocked(advisorsApi.changeAdvisorChecks).mockResolvedValue();
    vi.mocked(advisorsApi.listInsightsFilterValues).mockResolvedValue({
      serviceNames: ['mysql-prod', 'postgresql-prod'],
      nodeNames: ['node-1', 'node-2'],
    });
    // no run in progress
    vi.mocked(advisorsApi.listRuns).mockResolvedValue({
      totalItems: 0,
      totalPages: 0,
      results: [],
    });
  });

  const selectFilterOption = async (filterTestId: string, option: string) => {
    fireEvent.mouseDown(
      within(screen.getByTestId(filterTestId)).getByRole('combobox')
    );

    // 'hidden' skips the visibility computation, which crashes in jsdom:
    // nwsapi expands ':scope' with the listbox's unescaped React useId
    const listbox = await screen.findByRole('listbox', { hidden: true });
    fireEvent.click(within(listbox).getByText(option));
  };

  it('renders history items', async () => {
    renderComponent();

    await waitForRows();

    expect(
      screen.getByText('PostgreSQL super role detected')
    ).toBeInTheDocument();
  });

  it('renders each status as a color-coded chip', async () => {
    const statuses = [
      [AdvisorCheckResultStatus.ok, 'OK', 'MuiChip-colorSuccess'],
      [AdvisorCheckResultStatus.failed, 'Failed', 'MuiChip-colorError'],
      [AdvisorCheckResultStatus.error, 'Error', 'MuiChip-colorWarning'],
      [AdvisorCheckResultStatus.pending, 'Pending', 'MuiChip-colorInfo'],
      [AdvisorCheckResultStatus.notRun, 'Not run', 'MuiChip-colorDefault'],
    ] as const;
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: statuses.length,
      totalPages: 1,
      results: statuses.map(([status], i) => ({
        ...TEST_ITEM,
        id: `status-${i}`,
        status,
      })),
    });
    renderComponent();

    for (const [i, [, label, colorClass]] of statuses.entries()) {
      const row = await screen.findByTestId(`insight-row-status-${i}`);
      expect(within(row).getByText(label).closest('.MuiChip-root')).toHaveClass(
        'MuiChip-sizeSmall',
        colorClass
      );
    }
  });

  it('requests the first page by default', async () => {
    renderComponent();

    await waitForRows();

    expect(advisorsApi.listInsights).toHaveBeenCalledWith(
      expect.objectContaining({ pageIndex: 0, pageSize: 100 })
    );
  });

  it('passes the runId deep link to the API', async () => {
    renderComponent('/advisors/insights?runId=run-42');

    await waitForRows();

    expect(advisorsApi.listInsights).toHaveBeenCalledWith(
      expect.objectContaining({ runId: 'run-42' })
    );
  });

  it('reads filters and pagination from the URL (deep link)', async () => {
    renderComponent(
      '/advisors/insights?category=version_configuration&service=mysql-prod&page=2&pageSize=50'
    );

    await waitForRows();

    expect(advisorsApi.listInsights).toHaveBeenCalledWith(
      expect.objectContaining({
        category: 'version_configuration',
        serviceName: 'mysql-prod',
        pageIndex: 1,
        pageSize: 50,
      })
    );
  });

  it('requests the next page on pagination change', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByRole('button', { name: /go to next page/i }));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ pageIndex: 1 })
      )
    );
  });

  it('passes the service filter to the API and resets the page', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByRole('button', { name: /go to next page/i }));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ pageIndex: 1 })
      )
    );

    await selectFilterOption('serviceName-filter', 'mysql-prod');

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ serviceName: 'mysql-prod', pageIndex: 0 })
      )
    );
  });

  it('passes the node filter to the API', async () => {
    renderComponent();

    await waitForRows();

    await selectFilterOption('nodeName-filter', 'node-2');

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ nodeName: 'node-2', pageIndex: 0 })
      )
    );
  });

  it('clears all filters and resets to the first page', async () => {
    renderComponent();

    await waitForRows();

    expect(screen.getByTestId('clear-filters')).toBeDisabled();

    await selectFilterOption('serviceName-filter', 'mysql-prod');

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ serviceName: 'mysql-prod' })
      )
    );

    fireEvent.click(screen.getByTestId('clear-filters'));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenLastCalledWith(
        expect.objectContaining({ serviceName: undefined, pageIndex: 0 })
      )
    );
    expect(screen.getByTestId('clear-filters')).toBeDisabled();
  });

  it('refetches results and filter data on refresh', async () => {
    renderComponent();

    await waitForRows();

    const historyCalls = vi.mocked(advisorsApi.listInsights).mock.calls.length;
    const checksCalls = vi.mocked(advisorsApi.listAdvisorChecks).mock.calls
      .length;
    const filterValuesCalls = vi.mocked(advisorsApi.listInsightsFilterValues)
      .mock.calls.length;

    fireEvent.click(screen.getByTestId('refresh-insights'));

    await waitFor(() => {
      expect(vi.mocked(advisorsApi.listInsights).mock.calls.length).toBe(
        historyCalls + 1
      );
      expect(vi.mocked(advisorsApi.listAdvisorChecks).mock.calls.length).toBe(
        checksCalls + 1
      );
      expect(
        vi.mocked(advisorsApi.listInsightsFilterValues).mock.calls.length
      ).toBe(filterValuesCalls + 1);
    });
  });

  it('makes every column sortable except summary and actions', async () => {
    renderComponent();

    await waitForRows();

    // 'hidden' skips the visibility computation, which crashes in jsdom:
    // nwsapi chokes on MRT's unescaped React useId in the pagination select
    const summaryHeader = screen.getByRole('columnheader', {
      name: Messages.columns.summary,
      hidden: true,
    });
    expect(summaryHeader.querySelector('.MuiTableSortLabel-root')).toBeNull();

    const actionsHeader = screen.getByRole('columnheader', {
      name: Messages.columns.actions,
      hidden: true,
    });
    expect(actionsHeader.querySelector('.MuiTableSortLabel-root')).toBeNull();

    for (const name of [
      Messages.columns.service,
      Messages.columns.category,
      Messages.columns.severity,
      Messages.columns.status,
      Messages.columns.checkedAt,
    ]) {
      // sortable headers embed the sort hint in the accessible name
      const header = screen.getByRole('columnheader', {
        name: new RegExp(name),
        hidden: true,
      });
      expect(header.querySelector('.MuiTableSortLabel-root')).not.toBeNull();
    }
  });

  it('opens and closes the details pane from the row menu', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    fireEvent.click(await screen.findByTestId('action-view-details'));

    const pane = await screen.findByTestId('insight-details-pane');
    expect(pane).toBeInTheDocument();
    expect(screen.getByText(Messages.details.title)).toBeInTheDocument();
    expect(screen.getByTestId('insight-details-maximize')).toBeInTheDocument();
    // every open starts maximized, including from the row menu
    expect(
      within(pane).getByTestId('CloseFullscreenOutlinedIcon')
    ).toBeInTheDocument();

    // content from the selected insight
    expect(within(pane).getByText('MySQL is outdated')).toBeInTheDocument();
    expect(
      within(pane).getByText('Newer version of MySQL is available')
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId('details-field-check-name')).getByText(
        'mysql_version_check'
      )
    ).toBeInTheDocument();
    expect(
      within(screen.getByTestId('details-field-triggered-by')).getByText('User')
    ).toBeInTheDocument();
    // the service type is shown as Technology, with its display label
    expect(
      within(screen.getByTestId('details-field-technology')).getByText('MySQL')
    ).toBeInTheDocument();
    // populated topology fields and outcome
    expect(within(pane).getByText('prod')).toBeInTheDocument();
    expect(within(pane).getByText('mysql-cluster')).toBeInTheDocument();
    expect(within(pane).getByText('rs1')).toBeInTheDocument();
    expect(
      within(pane).getByText('Installed version: 5.7.30')
    ).toBeInTheDocument();
    // Region comes from labels, which this insight has none of
    expect(within(pane).getAllByText('—').length).toBeGreaterThanOrEqual(1);
    // the history record ID is shown as Check ID
    expect(
      within(screen.getByTestId('details-field-check-id')).getByText('result-1')
    ).toBeInTheDocument();
    // the labels section title is always shown, even without labels
    expect(within(pane).getByText(Messages.details.labels)).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('insight-details-close'));

    await waitFor(() =>
      expect(
        screen.queryByTestId('insight-details-pane')
      ).not.toBeInTheDocument()
    );
  });

  it('renders labels as chips verbatim and reads Region from its own field', async () => {
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      results: [
        {
          ...TEST_ITEM,
          region: 'us-east-1',
          az: 'us-east-1f',
          labels: {
            az: 'us-east-1f',
            // deliberately disagrees with the region field, to prove which one
            // the Region column renders
            region: 'stale-label-region',
            agent_type: 'qan-mysql-slowlog-agent',
          },
        },
      ],
    });

    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    fireEvent.click(await screen.findByTestId('action-view-details'));

    const pane = await screen.findByTestId('insight-details-pane');

    const region = screen.getByTestId('details-field-region');
    expect(within(region).getByText('us-east-1')).toBeInTheDocument();
    expect(
      within(region).queryByText('stale-label-region')
    ).not.toBeInTheDocument();

    expect(
      within(pane).getByText('agent_type: qan-mysql-slowlog-agent')
    ).toBeInTheDocument();
    // AZ has no field of its own; it is only reachable as a label chip
    expect(within(pane).getByText('az: us-east-1f')).toBeInTheDocument();
    expect(screen.queryByTestId('details-field-az')).not.toBeInTheDocument();
  });

  it('opens the details overlay maximized on row double-click', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.dblClick(screen.getByTestId('insight-row-result-1'));

    const pane = await screen.findByTestId('insight-details-pane');
    expect(within(pane).getByText('MySQL is outdated')).toBeInTheDocument();
    // a maximized pane shows the "collapse" toggle icon
    expect(
      within(pane).getByTestId('CloseFullscreenOutlinedIcon')
    ).toBeInTheDocument();
  });

  it('opens the details overlay maximized when deep-linked', async () => {
    renderComponent('/advisors/insights?insight=result-1');

    const pane = await screen.findByTestId('insight-details-pane');
    expect(
      within(pane).getByTestId('CloseFullscreenOutlinedIcon')
    ).toBeInTheDocument();
  });

  it('minimizes the details overlay only when the toggle is clicked', async () => {
    renderComponent('/advisors/insights?insight=result-1');

    const pane = await screen.findByTestId('insight-details-pane');
    fireEvent.click(screen.getByTestId('insight-details-maximize'));

    // the toggle drops it to the 60vh peek height
    expect(
      within(pane).getByTestId('OpenInFullOutlinedIcon')
    ).toBeInTheDocument();

    // the choice does not stick: the next open is maximized again
    fireEvent.click(screen.getByTestId('insight-details-close'));
    await waitForRows();
    fireEvent.dblClick(screen.getByTestId('insight-row-result-1'));

    const reopened = await screen.findByTestId('insight-details-pane');
    expect(
      within(reopened).getByTestId('CloseFullscreenOutlinedIcon')
    ).toBeInTheDocument();
  });

  it('copies the insight as a narrative text', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    fireEvent.click(await screen.findByTestId('action-copy-as-text'));

    const checkedAt = format(new Date(CHECKED_AT), TIME_FORMAT);
    const expected =
      `The Advisor Check "MySQL is outdated" completed at ${checkedAt} ` +
      'with status "Failed".\n' +
      '\n' +
      'Check Details:\n' +
      '  ID: result-1\n' +
      '  Run ID: run-1\n' +
      '  Check Name: mysql_version_check\n' +
      '  Category: Configuration\n' +
      '  Service Name: mysql-prod\n' +
      '  Service Type: mysql\n' +
      '  Node Name: node-1\n' +
      '  Environment: prod\n' +
      '  Cluster: mysql-cluster\n' +
      '  Replication Set: rs1\n' +
      '  Triggered By: User\n' +
      '  Summary: MySQL is outdated\n' +
      '  Description: Newer version of MySQL is available\n' +
      '  Outcome: Installed version: 5.7.30\n' +
      '  Severity: Warning\n' +
      '  Read More: https://percona.com';

    await waitFor(() =>
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(expected)
    );
    expect(
      await screen.findByText(Messages.success.copied)
    ).toBeInTheDocument();
  });

  it('copies a shareable URL that keeps the current filters', async () => {
    renderComponent('/advisors/insights?service=mysql-prod&page=2');

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    fireEvent.click(await screen.findByTestId('action-copy-url'));

    const { origin, pathname } = window.location;
    await waitFor(() =>
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        `${origin}${pathname}?service=mysql-prod&page=2&insight=result-1`
      )
    );
    expect(
      await screen.findByText(Messages.success.urlCopied)
    ).toBeInTheDocument();
  });

  it('dims rows whose checks are disabled', async () => {
    renderComponent();

    await waitForRows();

    // postgresql_super_role is disabled in the advisors fixture
    await waitFor(() =>
      expect(screen.getByTestId('insight-row-result-2')).toHaveAttribute(
        'data-check-disabled',
        'true'
      )
    );
    expect(screen.getByTestId('insight-row-result-1')).not.toHaveAttribute(
      'data-check-disabled'
    );
  });

  it("dims rows whose check is disabled for that row's service", async () => {
    vi.mocked(advisorsApi.listAdvisorChecks).mockResolvedValue(
      withDisabledService('mysql_version_check', 'service-1')
    );
    renderComponent();

    await waitForRows();

    await waitFor(() =>
      expect(screen.getByTestId('insight-row-result-1')).toHaveAttribute(
        'data-check-disabled',
        'true'
      )
    );
  });

  it("disables the check only for the row's service", async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    const item = await screen.findByTestId('action-disable-check');
    // the item stays disabled until the checks list resolves
    await waitFor(() =>
      expect(item).not.toHaveAttribute('aria-disabled', 'true')
    );
    expect(item).toHaveTextContent(Messages.actions.disableCheck);

    const checksCalls = vi.mocked(advisorsApi.listAdvisorChecks).mock.calls
      .length;
    fireEvent.click(item);

    await waitFor(() =>
      expect(advisorsApi.changeAdvisorChecks).toHaveBeenCalledWith(
        [
          {
            name: 'mysql_version_check',
            serviceIds: ['service-1'],
            enable: false,
          },
        ],
        expect.anything()
      )
    );
    expect(
      await screen.findByText(
        Messages.success.checkDisabled('MySQL version check', 'mysql-prod')
      )
    ).toBeInTheDocument();
    // the checks list refetches, so the menu reflects the new state
    await waitFor(() =>
      expect(
        vi.mocked(advisorsApi.listAdvisorChecks).mock.calls.length
      ).toBeGreaterThan(checksCalls)
    );
  });

  it('offers re-enabling a check disabled for that service', async () => {
    vi.mocked(advisorsApi.listAdvisorChecks).mockResolvedValue(
      withDisabledService('mysql_version_check', 'service-1')
    );
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    const item = await screen.findByTestId('action-disable-check');
    // the label flips only once the checks list resolves
    await waitFor(() =>
      expect(item).toHaveTextContent(Messages.actions.enableCheck)
    );

    fireEvent.click(item);

    await waitFor(() =>
      expect(advisorsApi.changeAdvisorChecks).toHaveBeenCalledWith(
        [
          {
            name: 'mysql_version_check',
            serviceIds: ['service-1'],
            enable: true,
          },
        ],
        expect.anything()
      )
    );
  });

  it('disables re-run and the per-service toggle for globally disabled checks', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-2-actions'));
    await screen.findByTestId('action-view-details');

    expect(screen.getByTestId('action-rerun-now')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    // a check that is off everywhere is re-enabled from the Advisor checks page
    expect(screen.getByTestId('action-disable-check')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
    expect(screen.getByTestId('action-filter-by-run-id')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
  });

  it("disables re-run when the check is off for the row's service", async () => {
    vi.mocked(advisorsApi.listAdvisorChecks).mockResolvedValue(
      withDisabledService('mysql_version_check', 'service-1')
    );
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    await screen.findByTestId('action-view-details');

    expect(screen.getByTestId('action-rerun-now')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
  });

  it('filters by run ID from the row menu, populates the input, then clears', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    fireEvent.click(await screen.findByTestId('action-filter-by-run-id'));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ runId: 'run-1', pageIndex: 0 })
      )
    );

    // the run-id input reflects the applied filter
    const input = within(screen.getByTestId('run-id-filter')).getByRole(
      'textbox',
      { hidden: true }
    );
    expect(input).toHaveValue('run-1');

    fireEvent.click(screen.getByTestId('clear-filters'));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenLastCalledWith(
        expect.objectContaining({ runId: undefined })
      )
    );
    expect(input).toHaveValue('');
  });

  it('marks rows with documentation using a non-clickable indicator', async () => {
    renderComponent();

    await waitForRows();

    const indicators = screen.getAllByTestId('insight-read-more-indicator');
    expect(indicators).toHaveLength(2);
    // it replaced a "Read more" link: it must not be a click target itself,
    // the real link lives in the details pane
    expect(screen.queryByRole('link', { name: /read more/i })).toBeNull();
    expect(indicators[0].closest('a')).toBeNull();
  });

  it('omits the documentation indicator when the insight has no URL', async () => {
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      results: [{ ...TEST_ITEM, readMoreUrl: '' }],
    });
    renderComponent();

    await waitForRows();

    expect(
      screen.queryByTestId('insight-read-more-indicator')
    ).not.toBeInTheDocument();
  });

  it('filters by check name from the row menu, then clears', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    fireEvent.click(await screen.findByTestId('action-filter-by-check-name'));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({
          checkName: 'mysql_version_check',
          pageIndex: 0,
        })
      )
    );

    fireEvent.click(screen.getByTestId('clear-filters'));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenLastCalledWith(
        expect.objectContaining({ checkName: undefined })
      )
    );
  });

  it('filters by a run ID typed into the input and committed with Enter', async () => {
    renderComponent();

    await waitForRows();

    const input = within(screen.getByTestId('run-id-filter')).getByRole(
      'textbox',
      { hidden: true }
    );
    fireEvent.change(input, { target: { value: 'run-77' } });
    fireEvent.keyDown(input, { key: 'Enter' });

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenCalledWith(
        expect.objectContaining({ runId: 'run-77', pageIndex: 0 })
      )
    );
  });

  it('re-runs the check from the row menu and links to the new run', async () => {
    renderComponent();

    await waitForRows();

    fireEvent.click(screen.getByTestId('insight-result-1-actions'));
    const rerun = await screen.findByTestId('action-rerun-now');
    // the item stays disabled until the checks list resolves
    await waitFor(() =>
      expect(rerun).not.toHaveAttribute('aria-disabled', 'true')
    );
    fireEvent.click(rerun);

    await waitFor(() =>
      expect(advisorsApi.startAdvisorChecks).toHaveBeenCalledWith(
        { names: ['mysql_version_check'], serviceIds: ['service-1'] },
        expect.anything()
      )
    );
    expect(
      await screen.findByText(
        Messages.success.rerunStarted('MySQL version check', 'mysql-prod', true)
      )
    ).toBeInTheDocument();
    expect(navigator.clipboard.writeText).toHaveBeenCalledWith('run-123');

    fireEvent.click(screen.getByTestId('view-run-results'));

    await waitFor(() =>
      expect(advisorsApi.listInsights).toHaveBeenLastCalledWith(
        expect.objectContaining({ runId: 'run-123' })
      )
    );
  });
  it('shows a pending insight without severity or check time, and keeps it from being re-run', async () => {
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      results: [PENDING_ITEM],
    });
    renderComponent();

    const row = await screen.findByTestId('insight-row-result-3');
    expect(within(row).getByText('Pending')).toBeInTheDocument();
    // severity and checked-at cells
    expect(within(row).getAllByText('—')).toHaveLength(2);

    fireEvent.click(screen.getByTestId('insight-result-3-actions'));
    await screen.findByTestId('action-view-details');
    expect(screen.getByTestId('action-rerun-now')).toHaveAttribute(
      'aria-disabled',
      'true'
    );
  });

  it('explains in the details pane why a check is pending', async () => {
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      results: [PENDING_ITEM],
    });
    renderComponent('/advisors/insights?insight=result-3');

    const pane = await screen.findByTestId('insight-details-pane');
    expect(
      within(pane).getByText(Messages.details.pendingOutcome)
    ).toBeInTheDocument();
  });

  it('copies a check that did not run as text without a completion time', async () => {
    vi.mocked(advisorsApi.listInsights).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      results: [{ ...PENDING_ITEM, status: AdvisorCheckResultStatus.notRun }],
    });
    renderComponent();

    fireEvent.click(await screen.findByTestId('insight-result-3-actions'));
    fireEvent.click(await screen.findByTestId('action-copy-as-text'));

    await waitFor(() =>
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        expect.stringMatching(
          /^The Advisor Check "MySQL version check" has status "Not run"\.\n/
        )
      )
    );
    expect(navigator.clipboard.writeText).not.toHaveBeenCalledWith(
      expect.stringContaining('Severity:')
    );
  });

  it('follows a run in progress, then reloads once more when it ends', async () => {
    const run = {
      id: 'run-open',
      triggeredBy: AdvisorCheckTriggeredBy.scheduler,
      status: AdvisorRunStatus.running,
      startedAt: '2026-08-04T20:05:00Z',
      plannedChecksCount: 40,
      plannedServicesCount: 2,
      checksCount: 12,
      servicesCount: 2,
      findingsCount: 0,
      errorsCount: 0,
      severityCounts: [],
      checkNames: [],
      serviceIds: [],
    };
    vi.mocked(advisorsApi.listRuns).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      results: [run],
    });

    vi.useFakeTimers();
    try {
      renderComponent();
      await act(() => vi.advanceTimersByTimeAsync(0));
      expect(advisorsApi.listInsights).toHaveBeenCalledTimes(1);

      await act(() => vi.advanceTimersByTimeAsync(10_000));
      expect(advisorsApi.listInsights).toHaveBeenCalledTimes(2);

      vi.mocked(advisorsApi.listRuns).mockResolvedValue({
        totalItems: 1,
        totalPages: 1,
        results: [{ ...run, status: AdvisorRunStatus.completed }],
      });
      await act(() => vi.advanceTimersByTimeAsync(10_000));
      // React Query hands over the finished run on a later tick
      await act(() => vi.advanceTimersByTimeAsync(1_000));
      // the regular poll plus one final reload for the finished run
      expect(advisorsApi.listInsights).toHaveBeenCalledTimes(4);

      // nothing is running anymore, so the polling stops
      await act(() => vi.advanceTimersByTimeAsync(60_000));
      expect(advisorsApi.listInsights).toHaveBeenCalledTimes(4);
    } finally {
      vi.useRealTimers();
    }
  });

  describe('email insights', () => {
    beforeEach(() => {
      // within the 200 insights one email can carry
      vi.mocked(advisorsApi.listInsights).mockResolvedValue({
        totalItems: 2,
        totalPages: 1,
        results: [TEST_ITEM, POSTGRESQL_ITEM],
      });
      vi.mocked(advisorsApi.emailInsights).mockResolvedValue({
        insightsCount: 2,
      });
    });

    const openEmailDialog = async () => {
      await waitForRows();
      fireEvent.click(screen.getByTestId('email-insights'));
      return screen.findByTestId('email-insights-dialog');
    };

    it('emails the filtered insights to the entered recipients on Enter', async () => {
      renderComponent(
        `/advisors/insights?service=mysql-prod&status=${AdvisorCheckResultStatus.failed}&runId=run-1`
      );

      const dialog = await openEmailDialog();
      expect(dialog).toHaveTextContent(
        'Email 2 insights matching the current filters.'
      );

      const input = screen.getByTestId('email-insights-addresses');
      fireEvent.change(input, {
        target: { value: 'dba@example.com, oncall@example.com' },
      });
      expect(dialog).toHaveTextContent('2 addresses.');
      fireEvent.keyDown(input, { key: 'Enter' });

      await waitFor(() =>
        expect(advisorsApi.emailInsights).toHaveBeenCalledWith(
          {
            runId: 'run-1',
            serviceName: 'mysql-prod',
            status: AdvisorCheckResultStatus.failed,
            emailAddresses: ['dba@example.com', 'oncall@example.com'],
          },
          expect.anything()
        )
      );
      expect(
        await screen.findByText('Emailed 2 insights to 2 recipients')
      ).toBeInTheDocument();
      await waitFor(() =>
        expect(
          screen.queryByTestId('email-insights-dialog')
        ).not.toBeInTheDocument()
      );
    });

    it('keeps Send disabled until every address is valid', async () => {
      renderComponent();

      const dialog = await openEmailDialog();
      expect(dialog).toHaveTextContent(
        'No filters are set, so this emails all 2 insights.'
      );
      const send = screen.getByTestId('email-insights-send');
      const input = screen.getByTestId('email-insights-addresses');
      expect(send).toBeDisabled();

      fireEvent.change(input, {
        target: { value: 'dba@example.com, secops@example.' },
      });
      expect(dialog).toHaveTextContent('Not a valid address: secops@example.');
      expect(send).toBeDisabled();
      fireEvent.keyDown(input, { key: 'Enter' });

      fireEvent.change(input, { target: { value: '' } });
      expect(dialog).toHaveTextContent(Messages.email.required);
      expect(send).toBeDisabled();

      fireEvent.change(input, {
        target: { value: 'dba@example.com, secops@example.com' },
      });
      expect(send).toBeEnabled();
      expect(advisorsApi.emailInsights).not.toHaveBeenCalled();
    });

    it('cancels with Escape without sending', async () => {
      renderComponent();

      await openEmailDialog();
      const input = screen.getByTestId('email-insights-addresses');
      fireEvent.change(input, { target: { value: 'dba@example.com' } });
      fireEvent.keyDown(input, { key: 'Escape' });

      await waitFor(() =>
        expect(
          screen.queryByTestId('email-insights-dialog')
        ).not.toBeInTheDocument()
      );
      expect(advisorsApi.emailInsights).not.toHaveBeenCalled();
    });

    it('asks to narrow the filters when more than 200 insights match', async () => {
      vi.mocked(advisorsApi.listInsights).mockResolvedValue({
        totalItems: 250,
        totalPages: 3,
        results: [TEST_ITEM, POSTGRESQL_ITEM],
      });
      renderComponent();

      await openEmailDialog();
      expect(screen.getByTestId('email-insights-too-many')).toHaveTextContent(
        'Narrow the filters to 200 insights or fewer.'
      );
      expect(screen.getByTestId('email-insights-send')).toBeDisabled();
    });
  });
});
