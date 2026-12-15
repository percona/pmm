import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import { TEST_USER_VIEWER } from 'utils/testStubs';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import * as templatesApi from 'api/alert-templates';
import * as foldersHook from 'hooks/api/useFolders';
import * as groupsHook from 'hooks/api/useFolderRuleGroups';
import {
  ParamType,
  ParamUnit,
  Severity,
  Template,
  TemplateCategory,
  TemplateSource,
} from 'types/alert-templates.types';
import { CreateAlertFromTemplate } from './CreateAlertFromTemplate';
import { Messages } from './CreateAlertFromTemplate.messages';

vi.mock('api/alert-templates');
vi.mock('hooks/api/useFolders', async (importOriginal) => ({
  ...(await importOriginal<typeof foldersHook>()),
  useRuleFolders: vi.fn(),
}));
vi.mock('hooks/api/useFolderRuleGroups');

const template: Template = {
  name: 'pmm_node_high_cpu_load',
  summary: 'Node high CPU load',
  expr: 'up > [[ .threshold ]]',
  params: [
    {
      name: 'threshold',
      summary: 'Threshold',
      unit: ParamUnit.PERCENTAGE,
      type: ParamType.FLOAT,
      float: { default: 80, min: 0, max: 100 },
    },
  ],
  for: '300s',
  severity: Severity.WARNING,
  labels: {},
  annotations: {},
  source: TemplateSource.BUILT_IN,
  yaml: '',
  category: TemplateCategory.NODE,
};

const renderForm = () =>
  render(
    <TestWrapper>
      {wrapWithQueryProvider(
        wrapWithSnackbarProvider(<CreateAlertFromTemplate />)
      )}
    </TestWrapper>
  );

describe('CreateAlertFromTemplate form', () => {
  beforeAll(() => {
    // jsdom has no layout.
    Element.prototype.scrollIntoView = vi.fn();
  });

  beforeEach(() => {
    vi.mocked(templatesApi.listTemplates).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      templates: [template],
    });
    vi.mocked(foldersHook.useRuleFolders).mockReturnValue({
      data: [{ id: 1, uid: 'folder-1', title: 'Alerts' }],
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
    vi.mocked(groupsHook.useFolderRuleGroups).mockReturnValue({
      data: [],
      isLoading: false,
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any);
  });

  it('shows the errors of empty required fields and focuses the first one', async () => {
    renderForm();
    const templateInput = await screen.findByRole('combobox', {
      name: /template/i,
    });
    fireEvent.change(templateInput, { target: { value: 'Node' } });
    fireEvent.click(await screen.findByText('pmm_node_high_cpu_load'));
    await waitFor(() =>
      expect(screen.getByTestId('create-rule-submit')).toBeEnabled()
    );

    fireEvent.click(screen.getByTestId('create-rule-submit'));

    await waitFor(() =>
      expect(screen.getAllByText('This field is required')).toHaveLength(2)
    );
    expect(templatesApi.createRuleFromTemplate).not.toHaveBeenCalled();
    await waitFor(() =>
      expect(document.activeElement).toHaveAttribute('aria-invalid', 'true')
    );
  });

  it('rejects a parameter outside its range', async () => {
    renderForm();
    const templateInput = await screen.findByRole('combobox', {
      name: /template/i,
    });
    fireEvent.change(templateInput, { target: { value: 'Node' } });
    fireEvent.click(await screen.findByText('pmm_node_high_cpu_load'));

    const threshold = await screen.findByRole('spinbutton', {
      name: /threshold/i,
    });
    fireEvent.change(threshold, { target: { value: '150' } });
    fireEvent.click(screen.getByTestId('create-rule-submit'));

    expect(
      await screen.findByText('Value must be at most 100')
    ).toBeInTheDocument();
    expect(templatesApi.createRuleFromTemplate).not.toHaveBeenCalled();
  });

  const chooseTemplate = async () => {
    const templateInput = await screen.findByRole('combobox', {
      name: /template/i,
    });
    fireEvent.change(templateInput, { target: { value: 'cpu' } });
    fireEvent.click(await screen.findByText('pmm_node_high_cpu_load'));
  };

  const twoTemplates = () =>
    vi.mocked(templatesApi.listTemplates).mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [
        template,
        {
          ...template,
          name: 'pmm_mysql_down',
          summary: 'MySQL down',
          params: [],
          category: TemplateCategory.MYSQL,
        },
      ],
    });

  it('groups templates by category', async () => {
    twoTemplates();
    renderForm();
    const templateInput = await screen.findByRole('combobox', {
      name: /template/i,
    });

    fireEvent.keyDown(templateInput, { key: 'ArrowDown' });
    const listbox = await screen.findByRole('listbox');
    const groups = within(listbox)
      .getAllByRole('listitem')
      .map((group) => group.firstChild?.textContent);
    expect(groups).toEqual(['MySQL', 'Node']);
    expect(within(listbox).getByText('pmm_mysql_down')).toBeInTheDocument();
  });

  it('marks dynamic templates in the picker', async () => {
    vi.mocked(templatesApi.listTemplates).mockResolvedValue({
      totalItems: 2,
      totalPages: 1,
      templates: [
        {
          ...template,
          params: [{ ...template.params[0], overridable: true }],
        },
        {
          ...template,
          name: 'pmm_mysql_down',
          summary: 'MySQL down',
          params: [],
        },
      ],
    });
    renderForm();
    const templateInput = await screen.findByRole('combobox', {
      name: /template/i,
    });

    fireEvent.keyDown(templateInput, { key: 'ArrowDown' });
    await screen.findByRole('listbox');
    expect(
      screen.getByTestId('template-option-dynamic-pmm_node_high_cpu_load')
    ).toHaveTextContent('Dynamic');
    expect(
      screen.queryByTestId('template-option-dynamic-pmm_mysql_down')
    ).toBeNull();
  });

  it('searches templates by machine name', async () => {
    twoTemplates();
    renderForm();
    const templateInput = await screen.findByRole('combobox', {
      name: /template/i,
    });

    fireEvent.change(templateInput, { target: { value: 'mysql_down' } });
    await waitFor(() =>
      expect(screen.queryByText('Node high CPU load')).toBeNull()
    );
    expect(screen.getByText('MySQL down')).toBeInTheDocument();
  });

  it('shows the threshold with its unit, range, default, slider and dynamic note', async () => {
    vi.mocked(templatesApi.listTemplates).mockResolvedValue({
      totalItems: 1,
      totalPages: 1,
      templates: [
        {
          ...template,
          params: [{ ...template.params[0], overridable: true }],
        },
      ],
    });
    renderForm();
    await chooseTemplate();

    const step = await screen.findByTestId('create-rule-step-params');
    expect(step).toHaveTextContent('%');
    expect(step).toHaveTextContent('Range 0–100%, default 80%');
    expect(screen.getByTestId('param-slider-threshold')).toBeInTheDocument();
    const note = screen.getByTestId('param-dynamic-note-threshold');
    expect(note).toHaveTextContent('Dynamic threshold.');
    expect(
      within(note).getByRole('link', { name: Messages.params.dynamicLink })
    ).toHaveAttribute('href', expect.stringContaining('/inventory/nodes'));
  });

  it('describes the rule with the chosen threshold and pending period', async () => {
    renderForm();
    const sentence = screen.getByTestId('create-rule-summary-sentence');
    expect(sentence).toHaveTextContent('Choose a template');

    await chooseTemplate();
    await waitFor(() =>
      expect(sentence).toHaveTextContent(
        'Fires when the value is above 80% for 5m.'
      )
    );

    fireEvent.change(screen.getByRole('spinbutton', { name: /threshold/i }), {
      target: { value: '95' },
    });
    fireEvent.click(screen.getByTestId('pendingPeriod-preset-10m'));
    await waitFor(() =>
      expect(sentence).toHaveTextContent(
        'Fires when the value is above 95% for 10m.'
      )
    );
  });

  it('lists what is still missing', async () => {
    renderForm();
    const checklist = screen.getByTestId('create-rule-checklist');
    expect(checklist).toHaveTextContent('Choose a template');
    expect(checklist).toHaveTextContent('Pick a folder');

    await chooseTemplate();
    await waitFor(() =>
      expect(checklist).not.toHaveTextContent('Choose a template')
    );
    expect(checklist).not.toHaveTextContent('Name the rule');
    expect(checklist).toHaveTextContent('Pick an evaluation group');
  });

  it('rejects a pending period shorter than the evaluation interval', async () => {
    renderForm();
    await chooseTemplate();

    const pending = await screen.findByRole('textbox', {
      name: /pending period/i,
    });
    fireEvent.change(pending, { target: { value: '30s' } });
    fireEvent.click(screen.getByTestId('create-rule-submit'));

    expect(
      await screen.findByText('Must be at least the evaluation interval (1m)')
    ).toBeInTheDocument();
  });

  it('tells viewers they have no access', () => {
    render(
      <TestWrapper userContext={{ isLoading: false, user: TEST_USER_VIEWER }}>
        {wrapWithQueryProvider(<CreateAlertFromTemplate />)}
      </TestWrapper>
    );

    expect(screen.getByTestId('unauthorized')).toBeInTheDocument();
    expect(screen.queryByTestId('create-rule-submit')).toBeNull();
  });

  it('puts Create alert rule before Cancel in the footer', async () => {
    renderForm();
    const submit = screen.getByTestId('create-rule-submit');
    const cancel = screen.getByTestId('create-rule-cancel');

    expect(submit.compareDocumentPosition(cancel)).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING
    );
  });
});
