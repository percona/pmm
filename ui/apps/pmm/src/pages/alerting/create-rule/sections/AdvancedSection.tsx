import type { FC } from 'react';
import Stack from '@mui/material/Stack';
import { CodeBlock } from '@percona/peak-ui';
import { TemplateSteps, TemplateStepsBlock } from 'components/template-steps';
import type { Template } from 'types/alert-templates.types';
import { Messages } from '../CreateAlertFromTemplate.messages';

interface Props {
  template: Template | null;
}

// Read-only view of the template's underlying queries.
export const AdvancedSection: FC<Props> = ({ template }) => {
  if (!template) {
    return null;
  }

  const summary = template.annotations?.summary;

  return (
    <Stack gap={2} data-testid="alert-rule-advanced-section">
      <TemplateSteps template={template} />
      {summary && (
        <TemplateStepsBlock
          title={Messages.advanced.ruleAlert}
          testId="template-alert"
        >
          <CodeBlock content={summary} wrap />
        </TemplateStepsBlock>
      )}
    </Stack>
  );
};

export default AdvancedSection;
