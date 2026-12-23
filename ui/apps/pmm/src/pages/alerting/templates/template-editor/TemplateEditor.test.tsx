import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { AxiosError, AxiosHeaders } from 'axios';
import { TestWrapper } from 'utils/testWrapper';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import * as templatesApi from 'api/alert-templates';
import {
  ParamType,
  ParamUnit,
  Severity,
  type Template,
  TemplateCategory,
  TemplateSource,
  type UpdateTemplateResponse,
} from 'types/alert-templates.types';
import { TemplateEditor } from './TemplateEditor';
import { TemplateEditorMode } from './TemplateEditor.types';
import { EXAMPLE_TEMPLATE_YAML } from './TemplateEditor.utils';

vi.mock('api/alert-templates');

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

const serverError = (message: string) =>
  new AxiosError('Request failed', 'ERR_BAD_REQUEST', undefined, undefined, {
    data: { message },
    status: 400,
    statusText: 'Bad Request',
    headers: {},
    config: { headers: new AxiosHeaders() },
  });

const renderEditor = (
  props: Partial<Parameters<typeof TemplateEditor>[0]> = {}
) => {
  const onCancel = vi.fn();
  const onSaved = vi.fn();
  const onDirtyChange = vi.fn();
  render(
    <TestWrapper>
      {wrapWithQueryProvider(
        wrapWithSnackbarProvider(
          <TemplateEditor
            mode={TemplateEditorMode.CREATE}
            initialYaml=""
            onCancel={onCancel}
            onSaved={onSaved}
            onDirtyChange={onDirtyChange}
            {...props}
          />
        )
      )}
    </TestWrapper>
  );
  return { onCancel, onSaved, onDirtyChange };
};

const editor = () =>
  within(screen.getByTestId('template-editor-editor')).getByRole('textbox');
const type = (value: string) =>
  fireEvent.change(editor(), { target: { value } });

describe('TemplateEditor', () => {
  beforeEach(() => {
    createTemplateMock.mockReset();
    updateTemplateMock.mockReset();
  });

  it('previews the template from the dry run and enables Add once it passes', async () => {
    createTemplateMock.mockResolvedValue({
      templates: [makeTemplate('my_rule', 'My rule')],
    });
    const { onSaved } = renderEditor();
    expect(screen.getByTestId('template-editor-submit')).toBeDisabled();

    type(yamlFor('my_rule', 'My rule'));

    const preview = screen.getByTestId('template-editor-preview');
    expect(await within(preview).findByText('My rule')).toBeInTheDocument();
    expect(createTemplateMock).toHaveBeenLastCalledWith(
      { yaml: yamlFor('my_rule', 'My rule'), dryRun: true },
      expect.anything()
    );
    await waitFor(() =>
      expect(screen.getByTestId('template-editor-submit')).toBeEnabled()
    );

    createTemplateMock.mockResolvedValue({ templates: [] });
    fireEvent.click(screen.getByTestId('template-editor-submit'));
    await waitFor(() =>
      expect(createTemplateMock).toHaveBeenLastCalledWith({
        yaml: yamlFor('my_rule', 'My rule'),
      })
    );
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
  });

  it('dry-runs only once typing pauses', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    createTemplateMock.mockResolvedValue({ templates: [] });
    renderEditor();

    type('templates: []');
    type(yamlFor('a', 'A'));
    await act(() => vi.advanceTimersByTimeAsync(500));
    vi.useRealTimers();

    await waitFor(() => expect(createTemplateMock).toHaveBeenCalledTimes(1));
    expect(createTemplateMock).toHaveBeenCalledWith(
      { yaml: yamlFor('a', 'A'), dryRun: true },
      expect.anything()
    );
  });

  it("shows the server's error inline and keeps Add disabled", async () => {
    createTemplateMock.mockRejectedValue(
      serverError('Failed to parse rule template: yaml: line 1: oops.')
    );
    renderEditor();

    type('templates: []');

    expect(
      await screen.findByTestId('template-editor-dry-run-error')
    ).toHaveTextContent('Failed to parse rule template: yaml: line 1: oops.');
    expect(screen.getByTestId('template-editor-submit')).toBeDisabled();
  });

  it('inserts the example into an empty editor', () => {
    renderEditor();
    fireEvent.click(screen.getByTestId('template-editor-insert-example'));

    expect(editor()).toHaveValue(EXAMPLE_TEMPLATE_YAML);
    expect(screen.getByTestId('template-editor-insert-example')).toBeDisabled();
  });

  it('reports unsaved changes to the page', () => {
    createTemplateMock.mockResolvedValue({ templates: [] });
    const { onDirtyChange } = renderEditor();
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);

    type('templates: []');
    expect(onDirtyChange).toHaveBeenLastCalledWith(true);

    type('');
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);
  });

  it('cancels', () => {
    const { onCancel } = renderEditor();
    fireEvent.click(screen.getByTestId('template-editor-cancel'));

    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  describe('edit mode', () => {
    const stored = makeTemplate('my_rule', 'My rule');

    const renderEdit = () =>
      renderEditor({
        mode: TemplateEditorMode.EDIT,
        template: stored,
        initialYaml: stored.yaml,
      });

    it('locks the name line', async () => {
      updateTemplateMock.mockResolvedValue({ template: stored });
      renderEdit();

      type(yamlFor('other_name', 'My rule'));

      expect(editor()).toHaveValue(stored.yaml);
      expect(screen.getByText(/The name line is locked/)).toBeInTheDocument();
    });

    it('lets the editor be cleared to paste a new version', () => {
      updateTemplateMock.mockResolvedValue({ template: stored });
      renderEdit();

      type('');

      expect(editor()).toHaveValue('');
    });

    it('lists what changed and saves the update', async () => {
      // The dry run reports what the server would store for the YAML it gets.
      updateTemplateMock.mockImplementation(async ({ yaml }) => ({
        template: yaml.includes('Renamed')
          ? { ...stored, summary: 'Renamed', severity: Severity.CRITICAL, yaml }
          : stored,
      }));
      const { onSaved } = renderEdit();
      expect(screen.getByTestId('template-editor-submit')).toBeDisabled();

      type(yamlFor('my_rule', 'Renamed'));

      await waitFor(() =>
        expect(screen.getByTestId('template-editor-changes')).toHaveTextContent(
          'Summary'
        )
      );
      const changes = screen.getByTestId('template-editor-changes');
      expect(changes).toHaveTextContent('Severity');
      expect(
        screen.getByTestId('template-editor-unsaved-count')
      ).toHaveTextContent('2 unsaved changes');
      expect(updateTemplateMock).toHaveBeenCalledWith(
        { name: 'my_rule', yaml: yamlFor('my_rule', 'Renamed'), dryRun: true },
        expect.anything()
      );

      await waitFor(() =>
        expect(screen.getByTestId('template-editor-submit')).toBeEnabled()
      );
      fireEvent.click(screen.getByTestId('template-editor-submit'));
      await waitFor(() =>
        expect(updateTemplateMock).toHaveBeenLastCalledWith({
          name: 'my_rule',
          yaml: yamlFor('my_rule', 'Renamed'),
        })
      );
      await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(1));
    });

    it('stays while saving, so a refused save shows its error', async () => {
      let refuse: (error: unknown) => void = () => {};
      updateTemplateMock.mockImplementation(({ yaml, dryRun }) =>
        dryRun
          ? Promise.resolve({
              template: { ...stored, summary: 'Renamed', yaml },
            })
          : new Promise<UpdateTemplateResponse>((_, reject) => {
              refuse = reject;
            })
      );
      const { onCancel, onSaved } = renderEdit();
      type(yamlFor('my_rule', 'Renamed'));
      await waitFor(() =>
        expect(screen.getByTestId('template-editor-submit')).toBeEnabled()
      );

      fireEvent.click(screen.getByTestId('template-editor-submit'));
      await waitFor(() =>
        expect(updateTemplateMock).toHaveBeenLastCalledWith({
          name: 'my_rule',
          yaml: yamlFor('my_rule', 'Renamed'),
        })
      );
      fireEvent.click(screen.getByTestId('template-editor-cancel'));
      expect(onCancel).not.toHaveBeenCalled();

      act(() => refuse(serverError('Template is in use.')));
      expect(
        await screen.findByTestId('template-editor-save-error')
      ).toHaveTextContent('Template is in use.');
      expect(onSaved).not.toHaveBeenCalled();
    });

    it('shows the generic file name when duplicating', () => {
      renderEditor({
        mode: TemplateEditorMode.DUPLICATE,
        template: stored,
        initialYaml: yamlFor('my_rule_copy', 'My rule (copy)'),
      });

      expect(screen.getByText('template.yaml')).toBeInTheDocument();
      expect(screen.queryByText('my_rule.yaml')).toBeNull();
    });
  });

  describe('matches the design per mode', () => {
    it('adding offers the example, upload and Add template', () => {
      renderEditor();

      expect(screen.queryByTestId('template-editor-drop-hint')).toBeNull();
      expect(screen.getByTestId('template-editor-upload')).toBeInTheDocument();
      expect(
        screen.getByTestId('template-editor-insert-example')
      ).toBeInTheDocument();
      expect(screen.getByTestId('template-editor-submit')).toHaveTextContent(
        'Add template'
      );
    });

    it('duplicating names the source and adds a copy', async () => {
      createTemplateMock.mockResolvedValue({
        templates: [makeTemplate('my_rule_copy', 'My rule (copy)')],
      });
      renderEditor({
        mode: TemplateEditorMode.DUPLICATE,
        template: makeTemplate('my_rule', 'My rule'),
        initialYaml: yamlFor('my_rule_copy', 'My rule (copy)'),
      });

      expect(screen.getByTestId('template-editor-subtitle')).toHaveTextContent(
        'Copy of My rule.'
      );
      expect(screen.queryByTestId('template-editor-insert-example')).toBeNull();
      expect(screen.getByTestId('template-editor-submit')).toHaveTextContent(
        'Add copy'
      );
      expect(
        await screen.findByTestId('template-editor-preview-fields')
      ).toHaveTextContent('my_rule_copy');
    });

    it('previews parameters as the details pane formats them', async () => {
      createTemplateMock.mockResolvedValue({
        templates: [
          {
            ...makeTemplate('my_rule', 'My rule'),
            params: [
              {
                name: 'threshold',
                summary: 'Lag',
                unit: ParamUnit.SECONDS,
                type: ParamType.FLOAT,
                float: { default: 60, min: 0 },
              },
            ],
          },
        ],
      });
      renderEditor({ initialYaml: yamlFor('my_rule', 'My rule') });

      const preview = await screen.findByTestId(
        'template-editor-preview-fields'
      );
      expect(preview).toHaveTextContent('threshold · default 60s · 0 – ∞s');
    });

    it('editing explains the locked name and saves changes', () => {
      const stored = makeTemplate('my_rule', 'My rule');
      renderEditor({
        mode: TemplateEditorMode.EDIT,
        template: stored,
        initialYaml: stored.yaml,
      });

      expect(
        within(screen.getByTestId('template-editor-subtitle')).getByRole(
          'link',
          { name: 'Template format reference' }
        )
      ).toBeInTheDocument();
      expect(
        screen.getByTestId('template-editor-name-locked')
      ).toHaveTextContent('The name line is locked');
      expect(screen.getByTestId('template-editor-submit')).toHaveTextContent(
        'Save changes'
      );
    });

    it('says what to fix when the server rejects the template', async () => {
      createTemplateMock.mockRejectedValue(serverError('Bad template.'));
      renderEditor();
      type('templates: []');

      expect(
        await screen.findByTestId('template-editor-fix-note')
      ).toHaveTextContent('Fix the problem to continue');
    });
  });

  describe('syntax check and line marks', () => {
    const lineMark = (line: number) =>
      within(screen.getByTestId('template-editor-editor'))
        .getAllByText(String(line))
        .map((el) =>
          el.closest('[data-line-mark]')?.getAttribute('data-line-mark')
        )
        .find(Boolean);

    it('reports a YAML syntax error at once, marks its line and skips the server', async () => {
      renderEditor();
      type('templates:\n  - name: [broken\n');

      const error = await screen.findByTestId('template-editor-syntax-error');
      expect(error).toHaveTextContent('YAML syntax error at line');
      expect(lineMark(3) ?? lineMark(2)).toBe('error');
      expect(screen.getByTestId('template-editor-submit')).toBeDisabled();
      await new Promise((resolve) => setTimeout(resolve, 500));
      expect(createTemplateMock).not.toHaveBeenCalled();
    });

    it('marks the lines a duplicate rewrote', () => {
      createTemplateMock.mockResolvedValue({ templates: [] });
      const source = makeTemplate('my_rule', 'My rule');
      renderEditor({
        mode: TemplateEditorMode.DUPLICATE,
        template: source,
        initialYaml: yamlFor('my_rule_copy', 'My rule (copy)'),
      });

      expect(lineMark(2)).toBe('changed');
      expect(lineMark(3)).toBe('changed');
      expect(lineMark(4)).toBeUndefined();
    });

    it('locks the name line and marks edited lines', () => {
      updateTemplateMock.mockResolvedValue({
        template: makeTemplate('my_rule', 'My rule'),
      });
      const stored = makeTemplate('my_rule', 'My rule');
      renderEditor({
        mode: TemplateEditorMode.EDIT,
        template: stored,
        initialYaml: stored.yaml,
      });
      expect(lineMark(2)).toBe('locked');
      expect(lineMark(3)).toBeUndefined();

      type(yamlFor('my_rule', 'Renamed'));
      expect(lineMark(3)).toBe('changed');
    });

    it('shows old and new values of what changed', async () => {
      const stored = {
        ...makeTemplate('my_rule', 'My rule'),
        params: [
          {
            name: 'threshold',
            summary: 'Lag',
            unit: ParamUnit.SECONDS,
            type: ParamType.FLOAT,
            float: { default: 60, min: 0, max: 86400 },
          },
        ],
      };
      updateTemplateMock.mockImplementation(async ({ yaml }) => ({
        template: yaml.includes('Renamed')
          ? {
              ...stored,
              summary: 'Renamed',
              params: [
                {
                  ...stored.params[0],
                  float: { default: 120, min: 0, max: 86400 },
                },
              ],
            }
          : stored,
      }));
      renderEditor({
        mode: TemplateEditorMode.EDIT,
        template: stored,
        initialYaml: stored.yaml,
      });

      type(yamlFor('my_rule', 'Renamed'));

      await waitFor(() =>
        expect(screen.getByTestId('template-editor-changes')).toHaveTextContent(
          'Summary: My rule → Renamed'
        )
      );
      expect(screen.getByTestId('template-editor-changes')).toHaveTextContent(
        'threshold default: 60s → 120s'
      );
    });
  });
});
