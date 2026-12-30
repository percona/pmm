import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Divider from '@mui/material/Divider';
import FormControlLabel from '@mui/material/FormControlLabel';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import { Chip, CodeBlock, LabeledContent } from '@percona/peak-ui';
import { useQueryClient } from '@tanstack/react-query';
import { useCreateViewerToken } from 'hooks/api/useServiceAccounts';
import { useUpdateSettings } from 'hooks/api/useSettings';
import { type FC, useState } from 'react';
import type { Settings } from 'types/settings.types';
import { MAX_LABEL_WIDTH } from '../../Settings.constants';
import { Messages } from './AiClients.messages';
import {
  buildMcpSnippets,
  getMcpEndpoint,
  type McpClientSnippets,
  type McpCredential,
  newServiceAccountName,
} from './AiClients.utils';
import { AssistantSection } from './AssistantSection';

type ClientTab = keyof McpClientSnippets;

export const AiClientsTab: FC<{ settings: Settings }> = ({ settings }) => {
  const queryClient = useQueryClient();
  const { mutate: updateSettings, isPending: isUpdating } = useUpdateSettings({
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: ['settings:readonly'] }),
  });
  const { mutate: createToken, isPending: isCreatingToken } =
    useCreateViewerToken();
  const [token, setToken] = useState<string>();
  const [clientTab, setClientTab] = useState<ClientTab>('claudeCode');

  const enabled = !!settings.mcpEnabled;
  const endpoint = getMcpEndpoint(
    settings.pmmPublicAddress,
    window.location.origin
  );

  const credential: McpCredential = settings.enableAccessControl
    ? { kind: 'basic' }
    : token
      ? { kind: 'token', token }
      : { kind: 'placeholder-token' };

  const snippets = buildMcpSnippets(endpoint, credential);

  const onCreateToken = () =>
    createToken(
      { name: newServiceAccountName(new Date()), days: Messages.tokenDays },
      { onSuccess: setToken }
    );

  return (
    <Stack
      gap={3}
      sx={{ maxWidth: MAX_LABEL_WIDTH }}
      data-testid="ai-clients-tab"
    >
      <Stack direction="row" gap={1} alignItems="center">
        <Typography variant="h5">{Messages.title}</Typography>
        <Chip label={Messages.techPreview} size="small" />
      </Stack>

      <Stack gap={0.5}>
        <FormControlLabel
          control={
            <Switch
              checked={enabled}
              disabled={isUpdating}
              onChange={(_, checked) => updateSettings({ enableMcp: checked })}
              slotProps={{
                input: { 'aria-describedby': 'mcp-switch-caption' },
              }}
              data-testid="mcp-enabled-switch"
            />
          }
          label={Messages.switchLabel}
        />
        <Typography
          id="mcp-switch-caption"
          variant="body2"
          color="text.secondary"
        >
          {Messages.switchCaption}
        </Typography>
      </Stack>

      {!enabled && (
        <Typography color="text.secondary" data-testid="mcp-off-hint">
          {Messages.offHint}
        </Typography>
      )}

      {enabled && (
        <>
          <LabeledContent
            label={Messages.endpointLabel}
            caption={Messages.endpointCaption}
          >
            <CodeBlock content={endpoint} copyable data-testid="mcp-endpoint" />
          </LabeledContent>

          <LabeledContent label={Messages.credentialsLabel}>
            {settings.enableAccessControl ? (
              <Alert severity="info" data-testid="mcp-access-control-note">
                {Messages.accessControlOn}
              </Alert>
            ) : (
              <Stack gap={1.5} alignItems="flex-start">
                <Typography variant="body2" color="text.secondary">
                  {Messages.tokenCaption}
                </Typography>
                {token ? (
                  <>
                    <Alert severity="warning" sx={{ alignSelf: 'stretch' }}>
                      {Messages.tokenCreated}
                    </Alert>
                    <CodeBlock
                      content={token}
                      copyable
                      sx={{ alignSelf: 'stretch' }}
                      data-testid="mcp-token"
                    />
                  </>
                ) : (
                  <Button
                    variant="outlined"
                    onClick={onCreateToken}
                    disabled={isCreatingToken}
                    data-testid="mcp-create-token"
                  >
                    {isCreatingToken
                      ? Messages.creatingToken
                      : Messages.createToken}
                  </Button>
                )}
              </Stack>
            )}
          </LabeledContent>

          <LabeledContent
            label={Messages.clientsLabel}
            caption={Messages.clientsCaption}
          >
            <Tabs
              value={clientTab}
              onChange={(_, value: ClientTab) => setClientTab(value)}
              sx={{ borderBottom: 1, borderColor: 'divider', mb: 1.5 }}
            >
              <Tab value="claudeCode" label={Messages.claudeCode} />
              <Tab value="cursor" label={Messages.cursor} />
              <Tab value="curl" label={Messages.curl} />
            </Tabs>
            <CodeBlock
              content={snippets[clientTab]}
              copyable
              wrap
              data-testid={`mcp-snippet-${clientTab}`}
            />
          </LabeledContent>

          <Alert severity="warning">{Messages.exfiltrationWarning}</Alert>

          <Link
            href={Messages.docsUrl}
            target="_blank"
            rel="noopener noreferrer"
          >
            {Messages.docsLink}
          </Link>
        </>
      )}

      <Divider />
      <AssistantSection mcpEnabled={enabled} />
    </Stack>
  );
};
