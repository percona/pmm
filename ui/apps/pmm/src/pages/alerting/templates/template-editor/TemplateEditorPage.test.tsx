import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import {
  createMemoryRouter,
  RouterProvider,
  useLocation,
} from 'react-router-dom';
import { pmmThemeOptions, ThemeContextProvider } from '@percona/peak-ui';
import { AuthContext } from 'contexts/auth';
import { UserContext } from 'contexts/user';
import * as templatesApi from 'api/alert-templates';
import { PMM_ALERTING_TEMPLATES_PATH } from 'lib/constants';
import {
  Severity,
  type Template,
  TemplateCategory,
  TemplateSource,
} from 'types/alert-templates.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import { TemplateEditorPage } from './TemplateEditorPage';
import type { TemplateEditorLocationState } from './TemplateEditor.types';

vi.mock('api/alert-templates');

const listTemplatesMock = vi.mocked(templatesApi.listTemplates);
const createTemplateMock = vi.mocked(templatesApi.createTemplate);
const updateTemplateMock = vi.mocked(templatesApi.updateTemplate);

const yamlFor = (name: string, summary: string) =>
  `templates:\n  - name: ${name}\n    summary: ${summary}\n    expr: up == 0\n`;

const makeTemplate = (name: string, summary: string): Template => ({
  name,
  summary,
  expr: 'up == 0',
  params: [],
  for: '60s',
  severity: Severity.WARNING,
  labels: {},
  annotations: {},
  source: TemplateSource.USER_API,
  yaml: yamlFor(name, summary),
  category: TemplateCategory.NODE,
});

const stored = makeTemplate('my_rule', 'My rule');

const List = () => {
  const { search } = useLocation();
  return <div data-testid="list">{search}</div>;
};

const renderAt = (
  pathname: string,
  search = '',
  state?: TemplateEditorLocationState,
  client?: QueryClient
) =>
  render(
    <AuthContext.Provider
      value={{ isLoading: false, isLoggedIn: true, isAnonymous: false }}
    >
      <UserContext.Provider value={{ isLoading: false, user: TEST_USER_ADMIN }}>
        <ThemeContextProvider themeOptions={pmmThemeOptions}>
          {wrapWithQueryProvider(
            wrapWithSnackbarProvider(
              <RouterProvider
                router={createMemoryRouter(
                  [
                    { path: PMM_ALERTING_TEMPLATES_PATH, element: <List /> },
                    {
                      path: `${PMM_ALERTING_TEMPLATES_PATH}/new`,
                      element: <TemplateEditorPage />,
                    },
                    {
                      path: `${PMM_ALERTING_TEMPLATES_PATH}/:name/edit`,
                      element: <TemplateEditorPage />,
                    },
                  ],
                  { initialEntries: [{ pathname, search, state }] }
                )}
              />
            ),
            client
          )}
        </ThemeContextProvider>
      </UserContext.Provider>
    </AuthContext.Provider>
  );

const editor = () =>
  within(screen.getByTestId('template-editor-editor')).getByRole('textbox');
const type = (value: string) =>
  fireEvent.change(editor(), { target: { value } });

describe('TemplateEditorPage', () => {
  beforeEach(() => {
    listTemplatesMock.mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      templates: [stored],
    });
    createTemplateMock.mockReset();
    updateTemplateMock.mockReset();
    updateTemplateMock.mockResolvedValue({ template: stored });
  });

  it('opens an empty editor for a new template', async () => {
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/new`);

    expect(
      await screen.findByRole('heading', { name: 'New alert template' })
    ).toBeInTheDocument();
    await screen.findByTestId('template-editor-editor');
    expect(editor()).toHaveValue('');
  });

  it('opens the stored YAML for editing', async () => {
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/my_rule/edit`);

    expect(
      await screen.findByRole('heading', { name: 'Edit template' })
    ).toBeInTheDocument();
    await screen.findByTestId('template-editor-editor');
    expect(editor()).toHaveValue(stored.yaml);
  });

  it('opens a renamed copy for duplicating and keeps it when the list changes', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    renderAt(
      `${PMM_ALERTING_TEMPLATES_PATH}/new`,
      '?from=my_rule',
      undefined,
      client
    );

    expect(
      await screen.findByRole('heading', { name: 'Duplicate template' })
    ).toBeInTheDocument();
    await screen.findByTestId('template-editor-editor');
    const copy =
      'templates:\n  - name: my_rule_copy\n    summary: "My rule (copy)"\n    expr: up == 0\n';
    expect(editor()).toHaveValue(copy);

    listTemplatesMock.mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [stored, makeTemplate('my_rule_copy', 'Copy')],
    });
    await act(() => client.invalidateQueries());

    expect(editor()).toHaveValue(copy);
  });

  it('says so when the template does not exist', async () => {
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/missing/edit`);

    expect(
      await screen.findByText(/The template was not found/)
    ).toBeInTheDocument();
    expect(screen.queryByTestId('template-editor-editor')).toBeNull();
  });

  it('returns to the list with its filters on Cancel when nothing changed', async () => {
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/my_rule/edit`, '', {
      listSearch: 'templates.globalFilter=my',
    });
    await screen.findByTestId('template-editor-editor');

    fireEvent.click(screen.getByTestId('template-editor-cancel'));

    expect(await screen.findByTestId('list')).toHaveTextContent(
      '?templates.globalFilter=my'
    );
    expect(screen.queryByTestId('template-editor-discard-dialog')).toBeNull();
  });

  it('asks before leaving with unsaved changes', async () => {
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/my_rule/edit`);
    await screen.findByTestId('template-editor-editor');
    type(yamlFor('my_rule', 'Renamed'));

    fireEvent.click(screen.getByTestId('template-editor-cancel'));
    expect(
      await screen.findByTestId('template-editor-discard-dialog')
    ).toBeInTheDocument();

    fireEvent.click(screen.getByTestId('template-editor-keep-editing'));
    await waitFor(() =>
      expect(screen.queryByTestId('template-editor-discard-dialog')).toBeNull()
    );
    expect(editor()).toHaveValue(yamlFor('my_rule', 'Renamed'));

    fireEvent.click(screen.getByTestId('template-editor-cancel'));
    fireEvent.click(await screen.findByTestId('template-editor-discard'));

    expect(await screen.findByTestId('list')).toBeInTheDocument();
  });

  it('returns to the list after saving an edit, without asking or opening details', async () => {
    updateTemplateMock.mockImplementation(async ({ yaml }) => ({
      template: { ...stored, summary: 'Renamed', yaml },
    }));
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/my_rule/edit`, '', {
      listSearch: 'templates.globalFilter=my',
    });
    await screen.findByTestId('template-editor-editor');
    type(yamlFor('my_rule', 'Renamed'));
    await waitFor(() =>
      expect(screen.getByTestId('template-editor-submit')).toBeEnabled()
    );

    fireEvent.click(screen.getByTestId('template-editor-submit'));

    expect(await screen.findByTestId('list')).toHaveTextContent(
      '?templates.globalFilter=my'
    );
    expect(screen.getByTestId('list')).not.toHaveTextContent('details');
    expect(screen.queryByTestId('template-editor-discard-dialog')).toBeNull();
  });

  it('returns to the list without opening details after adding a template', async () => {
    createTemplateMock.mockResolvedValue({
      templates: [makeTemplate('new_rule', 'New rule')],
    });
    renderAt(`${PMM_ALERTING_TEMPLATES_PATH}/new`, '', {
      listSearch: 'templates.globalFilter=my',
    });
    await screen.findByTestId('template-editor-editor');
    type(yamlFor('new_rule', 'New rule'));
    await waitFor(() =>
      expect(screen.getByTestId('template-editor-submit')).toBeEnabled()
    );

    fireEvent.click(screen.getByTestId('template-editor-submit'));

    expect(await screen.findByTestId('list')).toHaveTextContent(
      '?templates.globalFilter=my'
    );
    expect(screen.getByTestId('list')).not.toHaveTextContent('details');
    expect(screen.queryByTestId('template-editor-discard-dialog')).toBeNull();
  });
});
