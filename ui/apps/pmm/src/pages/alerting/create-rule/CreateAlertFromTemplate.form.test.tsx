import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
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

vi.mock('api/alert-templates');
vi.mock('hooks/api/useFolders', async (importOriginal) => ({
  ...(await importOriginal<typeof foldersHook>()),
  useFolders: vi.fn(),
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
    vi.mocked(foldersHook.useFolders).mockReturnValue({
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
});
