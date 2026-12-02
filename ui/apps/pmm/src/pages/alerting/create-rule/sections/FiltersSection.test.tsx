import { FC } from 'react';
import { render, screen } from '@testing-library/react';
import { FormProvider, useForm } from 'react-hook-form';
import { TestWrapper } from 'utils/testWrapper';
import {
  DatasourceType,
  Severity,
  Template,
  TemplateCategory,
  TemplateSource,
} from 'types/alert-templates.types';
import { CreateRuleFormValues } from '../CreateAlertFromTemplate.types';
import { Messages } from '../CreateAlertFromTemplate.messages';
import { FiltersSection } from './FiltersSection';

const baseTemplate: Template = {
  name: 'pmm_qan_slow_queries',
  summary: 'QAN slow queries',
  expr: '',
  params: [],
  for: '60s',
  severity: Severity.WARNING,
  labels: {},
  annotations: {},
  source: TemplateSource.BUILT_IN,
  yaml: '',
  category: TemplateCategory.QAN,
};

const Harness: FC<{ template: Template | null }> = ({ template }) => {
  const methods = useForm<CreateRuleFormValues>({
    defaultValues: { filters: [] },
  });
  return (
    <FormProvider {...methods}>
      <FiltersSection template={template} />
    </FormProvider>
  );
};

const renderSection = (template: Template | null) =>
  render(<Harness template={template} />, { wrapper: TestWrapper });

describe('FiltersSection', () => {
  it('shows the QAN hint for a ClickHouse template', () => {
    renderSection({
      ...baseTemplate,
      queries: [
        {
          refId: 'A',
          expr: 'SELECT 1',
          datasource: DatasourceType.CLICKHOUSE,
        },
      ],
    });

    expect(screen.getByTestId('filters-qan-hint')).toHaveTextContent(
      Messages.filters.qanHint
    );
  });

  it('omits the hint for a Metrics template or no template', () => {
    renderSection({
      ...baseTemplate,
      queries: [{ refId: 'A', expr: 'up', datasource: DatasourceType.METRICS }],
    });
    expect(screen.queryByTestId('filters-qan-hint')).not.toBeInTheDocument();

    renderSection(null);
    expect(screen.queryByTestId('filters-qan-hint')).not.toBeInTheDocument();
  });
});
