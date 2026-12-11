import type { FC } from 'react';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import RadioButtonUncheckedIcon from '@mui/icons-material/RadioButtonUnchecked';
import { useWatch } from 'react-hook-form';
import type { Template } from 'types/alert-templates.types';
import type { DashboardFolder } from 'types/folders.types';
import { describeFiresWhen } from 'utils/alert-templates.utils';
import { SEVERITY_OPTIONS } from '../CreateAlertFromTemplate.constants';
import { Messages } from '../CreateAlertFromTemplate.messages';
import type { CreateRuleFormValues } from '../CreateAlertFromTemplate.types';

interface Props {
  template: Template | null;
  folders: DashboardFolder[];
}

const Row: FC<{ label: string; value?: string }> = ({ label, value }) => (
  <Stack direction="row" justifyContent="space-between" gap={2}>
    <Typography variant="body2" color="text.secondary">
      {label}
    </Typography>
    <Typography
      variant="body2"
      textAlign="right"
      sx={{ overflowWrap: 'anywhere' }}
    >
      {value || '—'}
    </Typography>
  </Stack>
);

// What the rule will do, with the values chosen so far and what is still missing.
export const SummaryPanel: FC<Props> = ({ template, folders }) => {
  const values = useWatch<CreateRuleFormValues>();
  const folder = folders.find((f) => f.uid === values.folderUid);
  const severity = SEVERITY_OPTIONS.find((o) => o.value === values.severity);
  const filters = (values.filters ?? []).filter((f) => f?.label?.trim());

  const missing = [
    !template && Messages.summary.needs.template,
    !values.name?.trim() && Messages.summary.needs.name,
    !values.folderUid && Messages.summary.needs.folder,
    !values.group?.trim() && Messages.summary.needs.group,
  ].filter((item): item is string => !!item);

  return (
    <Paper
      variant="outlined"
      sx={{ p: 3, position: { lg: 'sticky' }, top: { lg: 16 } }}
      data-testid="create-rule-summary"
    >
      <Stack gap={2}>
        <Typography variant="h6">{Messages.summary.title}</Typography>
        <Typography variant="body1" data-testid="create-rule-summary-sentence">
          {template
            ? describeFiresWhen(template, {
                params: values.params as Record<
                  string,
                  number | boolean | string
                >,
                pending: values.pendingPeriod,
              })
            : Messages.summary.noTemplate}
        </Typography>
        <Stack gap={1}>
          <Row
            label={Messages.summary.fields.template}
            value={template ? template.summary || template.name : undefined}
          />
          <Row label={Messages.summary.fields.name} value={values.name} />
          <Row
            label={Messages.summary.fields.severity}
            value={severity?.label}
          />
          <Row label={Messages.summary.fields.folder} value={folder?.title} />
          <Row
            label={Messages.summary.fields.group}
            value={
              values.group
                ? Messages.summary.groupValue(
                    values.group,
                    values.interval ?? ''
                  )
                : undefined
            }
          />
          <Row
            label={Messages.summary.fields.pending}
            value={values.pendingPeriod}
          />
          <Row
            label={Messages.summary.fields.filters}
            value={String(filters.length)}
          />
        </Stack>
        <Stack gap={0.5} data-testid="create-rule-checklist">
          {missing.length === 0 ? (
            <Stack direction="row" gap={1} alignItems="center">
              <CheckCircleOutlineIcon fontSize="small" color="success" />
              <Typography variant="body2">{Messages.summary.ready}</Typography>
            </Stack>
          ) : (
            <>
              <Typography variant="body2" color="text.secondary">
                {Messages.summary.missing}
              </Typography>
              {missing.map((item) => (
                <Stack key={item} direction="row" gap={1} alignItems="center">
                  <RadioButtonUncheckedIcon fontSize="small" color="disabled" />
                  <Typography variant="body2">{item}</Typography>
                </Stack>
              ))}
            </>
          )}
        </Stack>
      </Stack>
    </Paper>
  );
};

export default SummaryPanel;
