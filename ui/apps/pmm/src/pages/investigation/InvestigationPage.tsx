import ArrowBack from '@mui/icons-material/ArrowBack';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import FormHelperText from '@mui/material/FormHelperText';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import Typography from '@mui/material/Typography';
import { Chip, EmptyState } from '@percona/peak-ui';
import { HttpStatusCode, isAxiosError } from 'axios';
import { Page } from 'components/page';
import {
  useInvestigation,
  useUpdateInvestigation,
} from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import { type FC, type ReactNode, useId, useMemo } from 'react';
import { Link, useParams } from 'react-router-dom';
import type { Investigation, SavedInvestigation } from 'types/assistant.types';
import { formatTime } from 'webmcp/assistant/blocks/blocks.utils';
import { Printable } from 'webmcp/assistant/export/Printable';
import { usePrint } from 'webmcp/assistant/export/usePrint';
import { parseEvidence } from 'webmcp/assistant/investigations/evidence';
import { ConfidenceNote } from 'webmcp/assistant/investigations/ConfidenceNote';
import { EvidenceList } from 'webmcp/assistant/investigations/EvidenceList';
import { Messages as InvestigationMessages } from 'webmcp/assistant/investigations/investigations.messages';
import { InvestigationText } from 'webmcp/assistant/investigations/InvestigationText';
import { SimilarInvestigations } from 'webmcp/assistant/investigations/SimilarInvestigations';
import { StatusChip } from 'webmcp/assistant/investigations/StatusChip';
import { TicketName } from 'webmcp/assistant/investigations/TicketName';
import { TimelineList } from 'webmcp/assistant/investigations/TimelineList';
import { LoadError } from 'webmcp/assistant/LoadError';
import { Section } from 'webmcp/assistant/Section';
import { InvestigationActions } from './InvestigationActions';
import { Messages } from './InvestigationPage.messages';

const ShareSwitch: FC<{ investigation: Investigation }> = ({
  investigation: { investigationId, shared, shareable, conversationId },
}) => {
  const helpId = useId();
  const { mutate: update, isPending } = useUpdateInvestigation();
  const isRefused = !shareable && !shared;
  const refusal = conversationId
    ? InvestigationMessages.notShareable
    : InvestigationMessages.noSavedChat;
  return (
    <Box sx={{ displayPrint: 'none' }}>
      <FormControlLabel
        label={InvestigationMessages.share}
        control={
          <Switch
            checked={shared}
            disabled={isPending || isRefused}
            onChange={(_, shared) => update({ investigationId, shared })}
            slotProps={{ input: { 'aria-describedby': helpId } }}
          />
        }
      />
      <FormHelperText id={helpId} sx={{ mt: 0 }}>
        {isRefused ? refusal : InvestigationMessages.shareHelp}
      </FormHelperText>
    </Box>
  );
};

const Details: FC<{ saved: SavedInvestigation }> = ({
  saved: { investigation, evidence: json },
}) => {
  const timezone = useTimezone();
  const { isPrinting, print } = usePrint();
  const { items, unreadable } = useMemo(() => parseEvidence(json), [json]);
  const {
    investigationId,
    status,
    serviceNames,
    ticketId,
    ticketUrl,
    timeline,
    isAuthor,
    createdAt,
    updatedAt,
  } = investigation;
  const [created, updated] = [createdAt, updatedAt].map((time) =>
    formatTime(time, timezone, new Date())
  );

  const renderText = (
    name: 'summary' | 'rootCause' | 'fix',
    details?: ReactNode
  ) => (
    <Section title={InvestigationMessages.fields[name]}>
      {investigation[name] ? (
        <InvestigationText>{investigation[name]}</InvestigationText>
      ) : (
        <Typography variant="body2" color="text.secondary">
          {Messages.noText}
        </Typography>
      )}
      {details}
    </Section>
  );

  return (
    <Printable title={investigation.title} isPrinting={isPrinting}>
      <Stack gap={3}>
        <Stack gap={1}>
          <Stack direction="row" flexWrap="wrap" alignItems="center" gap={1}>
            <StatusChip status={status} />
            {serviceNames.map((name) => (
              <Chip key={name} size="small" label={name} />
            ))}
            {ticketId && (
              <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
                {`${InvestigationMessages.ticket}: `}
                <TicketName ticketId={ticketId} ticketUrl={ticketUrl} />
              </Typography>
            )}
          </Stack>
          <Typography variant="body2" color="text.secondary">
            {`${InvestigationMessages.savedBy(investigation)} · ${Messages.times(created, updated)}`}
          </Typography>
        </Stack>
        <InvestigationActions
          investigation={investigation}
          evidence={items}
          onPrint={print}
        />
        {isAuthor && <ShareSwitch investigation={investigation} />}
        <Paper variant="outlined" sx={{ p: 2 }}>
          <Stack gap={2}>
            {renderText('summary')}
            {timeline.length > 0 && (
              <Section title={InvestigationMessages.fields.timeline}>
                <TimelineList events={timeline} />
              </Section>
            )}
            {renderText('rootCause', <ConfidenceNote {...investigation} />)}
            {renderText('fix')}
          </Stack>
        </Paper>
        <SimilarInvestigations investigationId={investigationId} />
        <Paper variant="outlined" sx={{ p: 2 }}>
          <Section title={InvestigationMessages.evidence}>
            <Stack gap={2}>
              <Typography variant="body2" color="text.secondary">
                {items.length > 0 ? Messages.evidenceNote : Messages.noEvidence}
              </Typography>
              <EvidenceList items={items} />
              {unreadable.length > 0 && (
                <Typography variant="body2" color="text.secondary">
                  {InvestigationMessages.unreadable(unreadable.length)}
                </Typography>
              )}
            </Stack>
          </Section>
        </Paper>
      </Stack>
    </Printable>
  );
};

export const InvestigationPage: FC = () => {
  const { id = '' } = useParams();
  const { data, error, refetch } = useInvestigation(id);
  const isGone =
    isAxiosError(error) && error.response?.status === HttpStatusCode.NotFound;

  const renderContent = () => {
    // Checked before the data, which can be of before the author stopped sharing it.
    if (isGone) {
      return (
        <EmptyState
          title={Messages.notFound}
          description={Messages.notFoundReason}
        />
      );
    }
    if (data) {
      return <Details key={id} saved={data} />;
    }
    return error ? (
      <LoadError message={Messages.failed} onRetry={() => void refetch()} />
    ) : (
      <Stack role="status" aria-label={Messages.loading} gap={2}>
        <Skeleton variant="rounded" height={32} width={320} />
        <Skeleton variant="rounded" height={240} />
      </Stack>
    );
  };

  return (
    <Page
      title={(!isGone && data?.investigation.title) || Messages.title}
      surface="canvas"
      topBar={
        <Button
          component={Link}
          to={INVESTIGATIONS_PATH}
          size="small"
          startIcon={<ArrowBack />}
          sx={{ alignSelf: 'flex-start' }}
        >
          {Messages.back}
        </Button>
      }
    >
      {renderContent()}
    </Page>
  );
};
