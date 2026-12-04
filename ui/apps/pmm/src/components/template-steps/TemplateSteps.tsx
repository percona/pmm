import type { FC, ReactNode } from 'react';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip, CodeBlock } from '@percona/peak-ui';
import type { DatasourceType, Template } from 'types/alert-templates.types';
import {
  formatDatasource,
  formatExpression,
  getDatasourceColor,
} from 'utils/alert-templates.utils';
import { Messages } from './TemplateSteps.messages';

interface BlockProps {
  title: string;
  testId: string;
  children: ReactNode;
}

export const TemplateStepsBlock: FC<BlockProps> = ({
  title,
  testId,
  children,
}) => (
  <Stack gap={1} data-testid={testId}>
    <Typography variant="subtitle2">{title}</Typography>
    {children}
  </Stack>
);

interface StepProps {
  refId: string;
  value: string;
  testId: string;
  badge?: ReactNode;
}

// One query/expression step of a multi-expression template, labelled by its ref ID.
const Step: FC<StepProps> = ({ refId, value, testId, badge }) => (
  <Stack gap={0.5}>
    <Stack direction="row" alignItems="center" gap={1}>
      <Typography variant="caption" color="text.secondary">
        {`${refId}:`}
      </Typography>
      {badge}
    </Stack>
    <CodeBlock content={value} copyable wrap data-testid={testId} />
  </Stack>
);

const DatasourceChip: FC<{ datasource?: DatasourceType; testId: string }> = ({
  datasource,
  testId,
}) => (
  <Chip
    size="small"
    label={formatDatasource(datasource)}
    color={getDatasourceColor(datasource)}
    data-testid={testId}
  />
);

// A template's queries, expressions and condition, or its single expression. Params are
// shown as raw `[[ .placeholder ]]` markers; the server fills them in when it creates a rule.
export const TemplateSteps: FC<{ template: Template }> = ({ template }) => {
  const { queries = [], expressions = [], condition } = template;

  return (
    <>
      {queries.length > 0 && (
        <TemplateStepsBlock title={Messages.queries} testId="template-queries">
          {queries.map((query) => (
            <Step
              key={query.refId}
              refId={query.refId}
              value={query.expr}
              testId={`template-query-${query.refId}`}
              badge={
                <DatasourceChip
                  datasource={query.datasource}
                  testId={`template-query-${query.refId}-datasource`}
                />
              }
            />
          ))}
        </TemplateStepsBlock>
      )}
      {expressions.length > 0 && (
        <TemplateStepsBlock
          title={Messages.expressions}
          testId="template-expressions"
        >
          {expressions.map((expression) => (
            <Step
              key={expression.refId}
              refId={expression.refId}
              value={formatExpression(expression)}
              testId={`template-expression-${expression.refId}`}
            />
          ))}
        </TemplateStepsBlock>
      )}
      {condition && (
        <TemplateStepsBlock
          title={Messages.condition}
          testId="template-condition"
        >
          <CodeBlock content={condition} />
        </TemplateStepsBlock>
      )}
      {/* Single-expression templates only. Gated on `queries` rather than
          `expressions` because the backend rejects a template that sets both
          `expr` and `queries`, but allows `queries` with no `expressions`. */}
      {queries.length === 0 && (
        <TemplateStepsBlock
          title={Messages.expression}
          testId="template-expression"
        >
          <CodeBlock content={template.expr} copyable wrap />
        </TemplateStepsBlock>
      )}
    </>
  );
};

export default TemplateSteps;
