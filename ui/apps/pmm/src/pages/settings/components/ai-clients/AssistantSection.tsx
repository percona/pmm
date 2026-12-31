import Alert from '@mui/material/Alert';
import CircularProgress from '@mui/material/CircularProgress';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Chip } from '@percona/peak-ui';
import { useAssistantSettings } from 'hooks/api/useAssistant';
import { ASSISTANT_USAGE_PATH } from 'lib/constants';
import { type FC, useEffect, useRef } from 'react';
import { Link as RouterLink, useLocation } from 'react-router-dom';
import { Messages as TabMessages } from './AiClients.messages';
import { AssistantSettingsForm } from './AssistantSettingsForm';
import { Messages } from './AssistantSettingsForm.messages';

const SECTION_ID = 'pmm-assistant';

export const AssistantSection: FC<{ mcpEnabled: boolean }> = ({
  mcpEnabled,
}) => {
  const { data: settings, isError } = useAssistantSettings();
  const { hash } = useLocation();
  const sectionRef = useRef<HTMLDivElement>(null);

  // The router does not scroll to a hash itself.
  useEffect(() => {
    if (hash === `#${SECTION_ID}`) {
      sectionRef.current?.scrollIntoView();
    }
  }, [hash]);

  return (
    <Stack ref={sectionRef} gap={2} data-testid="assistant-section">
      <Stack direction="row" gap={1} alignItems="center">
        <Typography variant="h5">{Messages.title}</Typography>
        <Chip label={TabMessages.techPreview} size="small" />
      </Stack>
      <Typography variant="body2" color="text.secondary">
        {Messages.intro}
      </Typography>
      {!mcpEnabled && (
        <Typography color="text.secondary" data-testid="assistant-needs-mcp">
          {Messages.needsMcp}
        </Typography>
      )}
      <Alert severity="warning">
        <Stack gap={1}>
          <span>{Messages.dataNotice}</span>
          <span>{Messages.costNotice}</span>
        </Stack>
      </Alert>
      {settings ? (
        <>
          <AssistantSettingsForm settings={settings} />
          <Link component={RouterLink} to={ASSISTANT_USAGE_PATH}>
            {Messages.usageLink}
          </Link>
        </>
      ) : isError ? (
        <Alert severity="error">{Messages.loadError}</Alert>
      ) : (
        <CircularProgress size={24} />
      )}
      <Link href={Messages.docsUrl} target="_blank" rel="noopener noreferrer">
        {Messages.docsLink}
      </Link>
    </Stack>
  );
};
