import type { FC } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import AddAlertOutlinedIcon from '@mui/icons-material/AddAlertOutlined';
import FileDownloadOutlinedIcon from '@mui/icons-material/FileDownloadOutlined';
import LibraryAddOutlinedIcon from '@mui/icons-material/LibraryAddOutlined';
import LinkOutlinedIcon from '@mui/icons-material/LinkOutlined';
import { type Template, TemplateSourceKind } from 'types/alert-templates.types';
import { getTemplateSourceKind } from 'utils/alert-templates.utils';
import { TemplateOverview } from './TemplateOverview';
import { Messages } from './TemplateDetailsPane.messages';

export interface TemplateDetailsActions {
  onCopyLink: () => void;
  onCreateRule: (template: Template) => void;
  // Unset when the user may not add templates.
  onDuplicate?: (template: Template) => void;
  onDownload: (template: Template) => void;
}

interface Props extends TemplateDetailsActions {
  template: Template;
}

export const TemplateDetailsTab: FC<Props> = ({
  template,
  onCopyLink,
  onCreateRule,
  onDuplicate,
  onDownload,
}) => {
  const isBuiltIn =
    getTemplateSourceKind(template) === TemplateSourceKind.BUILT_IN;

  return (
    <Stack gap={3} data-testid="template-details-tab">
      <Stack
        direction={{ xs: 'column', md: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'flex-start', md: 'center' }}
        gap={2}
      >
        <Stack gap={0.25} minWidth={0}>
          <Typography variant="h5" data-testid="template-details-title">
            {template.summary || template.name}
          </Typography>
          <Typography
            variant="body2"
            color="text.secondary"
            fontFamily="Roboto Mono, monospace"
          >
            {template.name}
          </Typography>
        </Stack>
        <Stack direction="row" gap={1} flexWrap="wrap">
          <Button
            variant="contained"
            startIcon={<AddAlertOutlinedIcon />}
            data-testid="template-details-create-rule"
            onClick={() => onCreateRule(template)}
          >
            {Messages.actions.createRule}
          </Button>
          {onDuplicate && (
            <Button
              variant="outlined"
              startIcon={<LibraryAddOutlinedIcon />}
              data-testid="template-details-duplicate"
              onClick={() => onDuplicate(template)}
            >
              {Messages.actions.duplicate}
            </Button>
          )}
          <Button
            variant="outlined"
            startIcon={<FileDownloadOutlinedIcon />}
            data-testid="template-details-download"
            onClick={() => onDownload(template)}
          >
            {Messages.actions.download}
          </Button>
          <Button
            variant="text"
            startIcon={<LinkOutlinedIcon />}
            data-testid="template-details-copy-link"
            onClick={onCopyLink}
          >
            {Messages.actions.copyLink}
          </Button>
        </Stack>
      </Stack>

      {isBuiltIn && (
        <Alert severity="info" data-testid="template-details-read-only">
          {Messages.readOnly}
        </Alert>
      )}

      <TemplateOverview template={template} />
    </Stack>
  );
};

export default TemplateDetailsTab;
