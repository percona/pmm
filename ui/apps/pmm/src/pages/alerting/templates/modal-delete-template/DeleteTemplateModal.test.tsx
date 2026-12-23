import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { TestWrapper } from 'utils/testWrapper';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import * as templatesApi from 'api/alert-templates';
import {
  Severity,
  TemplateCategory,
  TemplateSource,
  type Template,
} from 'types/alert-templates.types';
import { DeleteTemplateModal } from './DeleteTemplateModal';

vi.mock('api/alert-templates');

const template: Template = {
  name: 'custom_mysql_replication_lag',
  summary: 'MySQL replication lag is high (custom)',
  expr: 'up == 0',
  params: [],
  for: '300s',
  severity: Severity.WARNING,
  labels: {},
  annotations: {},
  source: TemplateSource.USER_API,
  yaml: '',
  category: TemplateCategory.MYSQL,
};

describe('DeleteTemplateModal', () => {
  it('names the template and says existing rules keep working', () => {
    render(
      <TestWrapper>
        {wrapWithQueryProvider(
          <DeleteTemplateModal open template={template} onClose={vi.fn()} />
        )}
      </TestWrapper>
    );

    expect(screen.getByText('Delete template?')).toBeInTheDocument();
    const name = screen.getByTestId('delete-template-name');
    expect(name).toHaveTextContent('MySQL replication lag is high (custom)');
    expect(name).toHaveTextContent('custom_mysql_replication_lag');
    expect(
      screen.getByText(/This permanently removes the template/)
    ).toBeInTheDocument();
    expect(
      screen.getByText(
        /Alert rules already created from this template keep working/
      )
    ).toBeInTheDocument();
    expect(screen.getByTestId('delete-template-confirm')).toHaveTextContent(
      'Delete template'
    );
  });

  it('reports the deleted template, then closes', async () => {
    vi.mocked(templatesApi.deleteTemplate).mockResolvedValue({});
    const onClose = vi.fn();
    const onDeleted = vi.fn();
    render(
      <TestWrapper>
        {wrapWithQueryProvider(
          wrapWithSnackbarProvider(
            <DeleteTemplateModal
              open
              template={template}
              onClose={onClose}
              onDeleted={onDeleted}
            />
          )
        )}
      </TestWrapper>
    );

    fireEvent.click(screen.getByTestId('delete-template-confirm'));

    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));
    expect(onDeleted).toHaveBeenCalledWith(template);
  });
});
