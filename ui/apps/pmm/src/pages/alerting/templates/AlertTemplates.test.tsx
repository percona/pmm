import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import { useLocation } from 'react-router-dom';
import { TestWrapper } from 'utils/testWrapper';
import { TEST_USER_EDITOR, TEST_USER_VIEWER } from 'utils/testStubs';
import type { User } from 'types/user.types';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import * as templatesApi from 'api/alert-templates';
import * as fileUtils from 'utils/file.utils';
import {
  ParamType,
  ParamUnit,
  Severity,
  Template,
  TemplateCategory,
  TemplateSource,
} from 'types/alert-templates.types';
import { AlertTemplates } from './AlertTemplates';
import { Messages } from './AlertTemplates.messages';

vi.mock('api/alert-templates');
vi.mock('utils/file.utils');
// The editor has its own tests; here only the props the page passes it matter.
vi.mock('./template-editor', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./template-editor')>()),
  TemplateEditorDialog: ({
    open,
    mode,
    initialYaml,
  }: {
    open: boolean;
    mode: string;
    initialYaml: string;
  }) =>
    open ? (
      <div
        data-testid="template-editor-stub"
        data-mode={mode}
        data-initial-yaml={initialYaml}
      />
    ) : null,
}));

const listTemplatesMock = vi.mocked(templatesApi.listTemplates);
const downloadTextFileMock = vi.mocked(fileUtils.downloadTextFile);

const makeTemplate = (
  name: string,
  source: TemplateSource,
  summary: string
): Template => ({
  name,
  summary,
  expr: 'up == 0',
  params: [],
  for: '60s',
  severity: Severity.WARNING,
  labels: {},
  annotations: {},
  source,
  yaml: `templates:\n  - name: ${name}\n    summary: ${summary}\n    expr: up == 0\n`,
  category: TemplateCategory.UNSPECIFIED,
});

const LocationDisplay = () => {
  const { search } = useLocation();
  return <div data-testid="location">{search}</div>;
};

const renderPage = (url = '/', user?: User, client?: QueryClient) =>
  render(
    <TestWrapper
      routerProps={{ initialEntries: [url] }}
      {...(user && { userContext: { isLoading: false, user } })}
    >
      {wrapWithQueryProvider(
        wrapWithSnackbarProvider(
          <>
            <AlertTemplates />
            <LocationDisplay />
          </>
        ),
        client
      )}
    </TestWrapper>
  );

describe('AlertTemplates', () => {
  beforeEach(() => {
    downloadTextFileMock.mockClear();
    listTemplatesMock.mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [
        makeTemplate('builtin_one', TemplateSource.BUILT_IN, 'Built-in one'),
        makeTemplate('user_one', TemplateSource.USER_API, 'User one'),
      ],
    });
  });

  it('renders template rows', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getByText('Built-in one')).toBeInTheDocument()
    );
    expect(screen.getByText('User one')).toBeInTheDocument();
  });

  it('marks only templates with overridable params as dynamic', async () => {
    const dynamic = makeTemplate(
      'dynamic_one',
      TemplateSource.BUILT_IN,
      'Dynamic one'
    );
    dynamic.params = [
      {
        name: 'threshold',
        summary: 'Threshold',
        unit: ParamUnit.PERCENTAGE,
        type: ParamType.FLOAT,
        overridable: true,
      },
    ];
    listTemplatesMock.mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [
        dynamic,
        makeTemplate('static_one', TemplateSource.BUILT_IN, 'Static one'),
      ],
    });

    renderPage();
    await waitFor(() =>
      expect(screen.getByText('Static one')).toBeInTheDocument()
    );
    const badges = screen.getAllByTestId('dynamic-template-badge');
    expect(badges).toHaveLength(1);
    expect(badges[0].closest('tr')).toHaveTextContent('Dynamic one');
  });

  it('shows the add button for admins', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getByTestId('add-alert-template')).toBeInTheDocument()
    );
  });

  it('lets editors manage templates', async () => {
    renderPage('/', TEST_USER_EDITOR);
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu')).toHaveLength(2)
    );
    expect(screen.getByTestId('add-alert-template')).toBeInTheDocument();

    fireEvent.click(screen.getAllByTestId('template-actions-menu')[1]);
    expect(
      await screen.findByTestId('edit-alert-template')
    ).not.toHaveAttribute('aria-disabled');
    expect(screen.getByTestId('delete-alert-template')).toBeInTheDocument();
  });

  it('leaves viewers read-only, without rule creation', async () => {
    renderPage('/', TEST_USER_VIEWER);
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu')).toHaveLength(2)
    );
    expect(screen.queryByTestId('add-alert-template')).toBeNull();
    expect(screen.queryByTestId('create-alert-rule')).toBeNull();

    fireEvent.click(screen.getAllByTestId('template-actions-menu')[1]);
    expect(
      await screen.findByTestId('view-alert-template')
    ).toBeInTheDocument();
    expect(screen.queryByTestId('duplicate-alert-template')).toBeNull();
    expect(screen.queryByTestId('edit-alert-template')).toBeNull();
    expect(screen.queryByTestId('delete-alert-template')).toBeNull();
  });

  it('disables edit and hides delete for built-in templates', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu')).toHaveLength(2)
    );
    // Row order matches data order: built-in first, user-created second.
    const [builtInMenu, userMenu] = screen.getAllByTestId(
      'template-actions-menu'
    );

    fireEvent.click(builtInMenu);
    const builtInEdit = await screen.findByTestId('edit-alert-template');
    expect(builtInEdit).toHaveAttribute('aria-disabled', 'true');
    expect(builtInEdit).toHaveTextContent('Built-in templates are read-only');
    expect(screen.getByTestId('view-alert-template')).toBeInTheDocument();
    expect(screen.queryByTestId('delete-alert-template')).toBeNull();
    fireEvent.keyDown(screen.getByTestId('view-alert-template'), {
      key: 'Escape',
    });
    await waitFor(() =>
      expect(screen.queryByTestId('view-alert-template')).toBeNull()
    );

    fireEvent.click(userMenu);
    const userEdit = await screen.findByTestId('edit-alert-template');
    expect(userEdit).not.toHaveAttribute('aria-disabled');
    expect(screen.getByTestId('delete-alert-template')).toBeInTheDocument();
  });

  it('opens the details pane from View details and puts it in the URL', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[0]);
    fireEvent.click(await screen.findByTestId('view-alert-template'));

    expect(
      await screen.findByTestId('template-details-title')
    ).toHaveTextContent('Built-in one');
    expect(
      screen.getByTestId('template-details-read-only')
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId('location')).toHaveTextContent(
        'details=builtin_one'
      )
    );

    fireEvent.click(screen.getByTestId('template-details-tab-raw-data'));
    expect(screen.getByTestId('template-details-yaml')).toHaveTextContent(
      'name: builtin_one'
    );

    fireEvent.click(screen.getByTestId('template-details-copy-link'));
    await waitFor(() =>
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        window.location.href
      )
    );

    fireEvent.click(screen.getByTestId('template-details-close'));
    await waitFor(() =>
      expect(screen.getByTestId('location')).not.toHaveTextContent('details=')
    );
  });

  it('steps through the visible rows with next and previous', async () => {
    renderPage('/?details=builtin_one');
    expect(
      await screen.findByTestId('template-details-title')
    ).toHaveTextContent('Built-in one');

    await waitFor(() =>
      expect(screen.getByTestId('template-details-next')).toBeEnabled()
    );
    fireEvent.click(screen.getByTestId('template-details-next'));
    await waitFor(() =>
      expect(screen.getByTestId('template-details-title')).toHaveTextContent(
        'User one'
      )
    );
    expect(screen.queryByTestId('template-details-read-only')).toBeNull();
    expect(screen.getByTestId('template-details-next')).toBeDisabled();

    fireEvent.click(screen.getByTestId('template-details-previous'));
    await waitFor(() =>
      expect(screen.getByTestId('template-details-title')).toHaveTextContent(
        'Built-in one'
      )
    );
  });

  it('opens a linked template even when the filters hide its row', async () => {
    renderPage('/?templates.f.source=custom&details=builtin_one');

    expect(
      await screen.findByTestId('template-details-title')
    ).toHaveTextContent('Built-in one');
    expect(screen.getByText('User one')).toBeInTheDocument();
    expect(screen.queryByText('builtin_one', { selector: 'td *' })).toBeNull();
    expect(screen.getByTestId('template-details-next')).toBeDisabled();
    expect(screen.getByTestId('template-details-previous')).toBeDisabled();
  });

  it('says so when the linked template does not exist', async () => {
    renderPage('/?details=no_such_template');

    expect(await screen.findByTestId('template-not-found')).toHaveTextContent(
      'Template "no_such_template" not found.'
    );
    expect(screen.queryByTestId('template-details-title')).toBeNull();
  });

  it('filters by source from the toolbar and keeps the filter in the URL', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getByText('Built-in one')).toBeInTheDocument()
    );

    fireEvent.mouseDown(
      within(screen.getByTestId('templates-source-filter')).getByRole(
        'combobox'
      )
    );
    fireEvent.click(await screen.findByRole('option', { name: 'Custom' }));

    await waitFor(() =>
      expect(screen.queryByText('Built-in one')).not.toBeInTheDocument()
    );
    expect(screen.getByText('User one')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId('location')).toHaveTextContent(
        'templates.f.source=custom'
      )
    );

    fireEvent.click(screen.getByTestId('clear-template-filters'));
    await waitFor(() =>
      expect(screen.getByText('Built-in one')).toBeInTheDocument()
    );
  });

  it('shows the machine name and source, without threshold or pending columns', async () => {
    const withThreshold = makeTemplate(
      'pmm_cpu_high',
      TemplateSource.BUILT_IN,
      'CPU high'
    );
    withThreshold.for = '300s';
    withThreshold.params = [
      {
        name: 'threshold',
        summary: 'Threshold',
        unit: ParamUnit.PERCENTAGE,
        type: ParamType.FLOAT,
        float: { default: 80 },
      },
    ];
    listTemplatesMock.mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      templates: [withThreshold],
    });

    renderPage();
    const row = (await screen.findByText('CPU high')).closest('tr');
    expect(row).toHaveTextContent('pmm_cpu_high');
    expect(row).toHaveTextContent('Built-in');
    expect(row).not.toHaveTextContent('80%');
    expect(screen.queryByText('Default threshold')).toBeNull();
    expect(row).not.toHaveTextContent('5m');
    expect(screen.queryByText('Pending')).toBeNull();
  });

  it('copies the template YAML from the row menu', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[0]);
    fireEvent.click(await screen.findByTestId('copy-alert-template'));

    await waitFor(() =>
      expect(navigator.clipboard.writeText).toHaveBeenCalledWith(
        'templates:\n  - name: builtin_one\n    summary: Built-in one\n    expr: up == 0\n'
      )
    );
  });

  it('exports the template YAML as a file from the row menu', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[0]);
    fireEvent.click(await screen.findByTestId('export-alert-template'));

    expect(downloadTextFileMock).toHaveBeenCalledWith(
      'builtin_one.yaml',
      'templates:\n  - name: builtin_one\n    summary: Built-in one\n    expr: up == 0\n'
    );
  });

  it('offers duplicate in the row menu only for admins', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[0]);
    expect(
      await screen.findByTestId('duplicate-alert-template')
    ).toBeInTheDocument();
  });

  it('opens the editor pre-filled when duplicating a template', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[0]);
    fireEvent.click(await screen.findByTestId('duplicate-alert-template'));

    const modal = await screen.findByTestId('template-editor-stub');
    expect(modal).toHaveAttribute(
      'data-initial-yaml',
      'templates:\n  - name: builtin_one_copy\n    summary: "Built-in one (copy)"\n    expr: up == 0\n'
    );
    expect(modal).toHaveAttribute('data-mode', 'duplicate');
  });

  it('keeps the duplicate YAML when the list changes while the editor is open', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    renderPage('/', undefined, client);
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[0]);
    fireEvent.click(await screen.findByTestId('duplicate-alert-template'));
    const yaml = (
      await screen.findByTestId('template-editor-stub')
    ).getAttribute('data-initial-yaml');

    listTemplatesMock.mockResolvedValue({
      totalItems: 3,
      totalPages: 1,
      templates: [
        makeTemplate('builtin_one', TemplateSource.BUILT_IN, 'Built-in one'),
        makeTemplate('user_one', TemplateSource.USER_API, 'User one'),
        makeTemplate('builtin_one_copy', TemplateSource.USER_API, 'Copy'),
      ],
    });
    await act(() => client.invalidateQueries());
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(3)
    );

    expect(screen.getByTestId('template-editor-stub')).toHaveAttribute(
      'data-initial-yaml',
      yaml
    );
  });

  it('opens the editor in edit mode with the stored YAML', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(screen.getAllByTestId('template-actions-menu')[1]);
    fireEvent.click(await screen.findByTestId('edit-alert-template'));

    const editor = await screen.findByTestId('template-editor-stub');
    expect(editor).toHaveAttribute('data-mode', 'edit');
    expect(editor).toHaveAttribute(
      'data-initial-yaml',
      'templates:\n  - name: user_one\n    summary: User one\n    expr: up == 0\n'
    );
  });

  it('keeps filtering in the toolbar: no filter row, column menus or toolbar toggles', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getByText('Built-in one')).toBeInTheDocument()
    );

    expect(screen.getByPlaceholderText(/search/i)).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: /column actions/i })
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: /show\/hide search/i })
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: /show\/hide columns/i })
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: /show\/hide filters/i })
    ).toBeNull();
  });

  it('shows severity the way the alerts list does', async () => {
    renderPage();
    const row = (await screen.findByText('Built-in one')).closest('tr');

    expect(
      within(row as HTMLElement).getByTestId('alert-severity-warning')
    ).toHaveTextContent('Warning');
  });

  it('filters by severity band, so Critical includes Emergency templates', async () => {
    const emergency = makeTemplate(
      'emergency_one',
      TemplateSource.USER_API,
      'Emergency one'
    );
    emergency.severity = Severity.EMERGENCY;
    listTemplatesMock.mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [
        emergency,
        makeTemplate('warning_one', TemplateSource.USER_API, 'Warning one'),
      ],
    });
    renderPage();
    await screen.findByText('Emergency one');

    fireEvent.mouseDown(
      within(screen.getByTestId('templates-severity-filter')).getByRole(
        'combobox'
      )
    );
    const options = within(await screen.findByRole('listbox'))
      .getAllByRole('option')
      .map((option) => option.textContent);
    expect(options).toEqual(['All', 'Critical', 'Error', 'Warning', 'Info']);
    fireEvent.click(screen.getByRole('option', { name: 'Critical' }));

    await waitFor(() =>
      expect(screen.queryByText('Warning one')).not.toBeInTheDocument()
    );
    expect(screen.getByText('Emergency one')).toBeInTheDocument();
  });

  it('shows the original level next to its band in the details pane', async () => {
    const emergency = makeTemplate(
      'emergency_one',
      TemplateSource.USER_API,
      'Emergency one'
    );
    emergency.severity = Severity.EMERGENCY;
    listTemplatesMock.mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      templates: [emergency],
    });
    renderPage('/?details=emergency_one');

    const pane = await screen.findByTestId('template-details-tab');
    expect(
      within(pane).getByTestId('alert-severity-critical')
    ).toBeInTheDocument();
    expect(pane).toHaveTextContent('Reported as Emergency');
  });

  it('shows the page description and the New template button in the header', async () => {
    renderPage();
    expect(
      await screen.findByText(/Ready-made alert rule definitions/)
    ).toBeInTheDocument();
    expect(screen.getByTestId('add-alert-template')).toHaveTextContent(
      'New template'
    );
  });

  it('counts templates per category, with icons, and only lists used categories', async () => {
    const node = makeTemplate('node_one', TemplateSource.USER_API, 'Node one');
    node.category = TemplateCategory.NODE;
    const mysql = makeTemplate(
      'mysql_one',
      TemplateSource.USER_API,
      'MySQL one'
    );
    mysql.category = TemplateCategory.MYSQL;
    const mysql2 = makeTemplate(
      'mysql_two',
      TemplateSource.USER_API,
      'MySQL two'
    );
    mysql2.category = TemplateCategory.MYSQL;
    listTemplatesMock.mockResolvedValue({
      totalItems: 3,
      totalPages: 1,
      templates: [node, mysql, mysql2],
    });
    renderPage();
    await screen.findByText('Node one');
    expect(
      screen
        .getByTestId(`template-category-${TemplateCategory.NODE}`)
        .querySelector('svg')
    ).not.toBeNull();

    fireEvent.mouseDown(
      within(screen.getByTestId('templates-category-filter')).getByRole(
        'combobox'
      )
    );
    const options = within(await screen.findByRole('listbox'))
      .getAllByRole('option')
      .map((option) => option.textContent);
    expect(options).toEqual(['All3', 'MySQL2', 'Node1']);
  });

  it('filters to dynamic templates and keeps it in the URL', async () => {
    const dynamic = makeTemplate(
      'dynamic_one',
      TemplateSource.BUILT_IN,
      'Dynamic one'
    );
    dynamic.params = [
      {
        name: 'threshold',
        summary: 'Threshold',
        unit: ParamUnit.PERCENTAGE,
        type: ParamType.FLOAT,
        overridable: true,
      },
    ];
    listTemplatesMock.mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [
        dynamic,
        makeTemplate('static_one', TemplateSource.BUILT_IN, 'Static one'),
      ],
    });
    renderPage();
    await screen.findByText('Static one');

    fireEvent.click(screen.getByTestId('dynamic-only-switch'));

    await waitFor(() =>
      expect(screen.queryByText('Static one')).not.toBeInTheDocument()
    );
    expect(screen.getByText('Dynamic one')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId('location')).toHaveTextContent(
        'templates.f.dynamic=true'
      )
    );
  });

  it('shows how many templates are selected, with download and clear', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    fireEvent.click(
      screen.getAllByRole('checkbox', { name: /toggle select row/i })[0]
    );

    const bar = await screen.findByTestId('template-selection-bar');
    expect(bar).toHaveTextContent('1 selected');
    expect(bar).toHaveTextContent('Download .yaml (1)');

    fireEvent.click(screen.getByTestId('clear-template-selection'));
    await waitFor(() =>
      expect(screen.queryByTestId('template-selection-bar')).toBeNull()
    );
  });

  it('shows a parameter as labeled fields in the details pane', async () => {
    const withParam = makeTemplate(
      'cpu_one',
      TemplateSource.BUILT_IN,
      'CPU one'
    );
    withParam.params = [
      {
        name: 'threshold',
        summary: 'CPU threshold',
        unit: ParamUnit.PERCENTAGE,
        type: ParamType.FLOAT,
        float: { default: 80, min: 0, max: 100 },
        overridable: true,
      },
    ];
    listTemplatesMock.mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      templates: [withParam],
    });
    renderPage('/?details=cpu_one');

    const param = await screen.findByTestId('template-param-threshold');
    expect(param).toHaveTextContent('CPU threshold80%');
    expect(param).toHaveTextContent('Allowed range0 – 100%');
    expect(param).toHaveTextContent('Per-node overrideDynamic');
    expect(param).toHaveTextContent('Parameter IDthreshold');
    expect(screen.getByTestId('template-details-tab')).not.toHaveTextContent(
      'Datasource'
    );
  });

  it('shows an error instead of the table when templates fail to load', async () => {
    listTemplatesMock.mockRejectedValue(new Error('boom'));
    renderPage();

    expect(
      await screen.findByTestId('alert-templates-load-error', undefined, {
        timeout: 5000,
      })
    ).toHaveTextContent(Messages.loadError);
    expect(screen.queryByText('Built-in one')).not.toBeInTheDocument();
  });

  it('shows a bulk export button once rows are selected and exports each one', async () => {
    renderPage();
    await waitFor(() =>
      expect(screen.getAllByTestId('template-actions-menu').length).toBe(2)
    );
    expect(screen.queryByTestId('export-selected-templates')).toBeNull();

    const checkboxes = screen.getAllByRole('checkbox', {
      name: /toggle select row/i,
    });
    fireEvent.click(checkboxes[0]);
    fireEvent.click(checkboxes[1]);

    const exportButton = await screen.findByTestId('export-selected-templates');
    fireEvent.click(exportButton);

    expect(downloadTextFileMock).toHaveBeenCalledWith(
      'builtin_one.yaml',
      'templates:\n  - name: builtin_one\n    summary: Built-in one\n    expr: up == 0\n'
    );
    expect(downloadTextFileMock).toHaveBeenCalledWith(
      'user_one.yaml',
      'templates:\n  - name: user_one\n    summary: User one\n    expr: up == 0\n'
    );
    expect(downloadTextFileMock).toHaveBeenCalledTimes(2);
  });
});
