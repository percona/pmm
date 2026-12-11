import AutoAwesomeOutlinedIcon from '@mui/icons-material/AutoAwesomeOutlined';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import { Chip, Table, type MRT_ColumnDef } from '@percona/peak-ui';
import { getMarkdownComponents } from 'components/adre/adre-chat-markdown.helpers';
import { useIncidents } from 'hooks/api/useAiGovernance';
import { type FC, type ReactNode, useMemo, useState } from 'react';
import Markdown from 'react-markdown';
import { Link as RouterLink } from 'react-router-dom';
import remarkGfm from 'remark-gfm';
import type {
  Incident,
  IncidentEvent,
  RcaConfidence,
} from 'types/aiGovernance.types';
import { Messages } from '../AiAgentsPage.messages';
import {
  assistantRcaUrl,
  formatTime,
  type StatusColor,
} from '../aiAgents.utils';
import { GovernanceErrorAlert } from './GovernanceErrorAlert';

const LOOKBACK_HOURS = [1, 3, 6, 24];
const DEFAULT_LOOKBACK_HOURS = 3;

const CONFIDENCE_COLORS: Record<RcaConfidence, StatusColor> = {
  high: 'success',
  medium: 'warning',
  low: 'default',
};

const EVENT_COLORS: Record<IncidentEvent['type'], StatusColor> = {
  change: 'warning',
  anomaly: 'error',
  recovered: 'success',
};

// The suggested fix carries SQL in backticks.
const InlineMarkdown: FC<{ text: string }> = ({ text }) => (
  <Markdown
    remarkPlugins={[remarkGfm]}
    components={getMarkdownComponents(text)}
  >
    {text}
  </Markdown>
);

const Section: FC<{ title: string; children: ReactNode }> = ({
  title,
  children,
}) => (
  <Stack sx={{ gap: 0.5 }}>
    <Typography variant="subtitle2">{title}</Typography>
    {children}
  </Stack>
);

const IncidentDetails: FC<{ incident: Incident }> = ({ incident }) => {
  const { rootCause } = incident;

  return (
    <Stack
      sx={{ gap: 2, py: 1, maxWidth: 1100 }}
      data-testid={`ai-incident-details-${incident.id}`}
    >
      <Section title={Messages.rca.symptom}>
        <Typography variant="body2">{incident.symptom}</Typography>
      </Section>
      <Section title={Messages.rca.rootCause}>
        <Typography variant="body2" data-testid="ai-incident-root-cause">
          {rootCause.layer} / {rootCause.entity}: {rootCause.summary}
        </Typography>
        {rootCause.change && (
          <Typography variant="body2" color="text.secondary">
            {Messages.rca.precededBy}: {rootCause.change}
          </Typography>
        )}
      </Section>
      <Box>
        <Button
          variant="outlined"
          size="small"
          component={RouterLink}
          to={assistantRcaUrl(incident)}
          startIcon={<AutoAwesomeOutlinedIcon />}
          data-testid={`ai-incident-ask-${incident.id}`}
        >
          {Messages.rca.askAssistant}
        </Button>
      </Box>
      <Section title={Messages.rca.fix}>
        <Box sx={{ '& p': { m: 0 } }} data-testid="ai-incident-fix">
          <InlineMarkdown text={rootCause.fix} />
        </Box>
      </Section>
      <Section title={Messages.rca.evidence}>
        <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
          {incident.evidence.map((line) => (
            <li key={line}>
              <Typography variant="body2">{line}</Typography>
            </li>
          ))}
        </Box>
      </Section>
      <Section title={Messages.rca.timeline}>
        <Stack sx={{ gap: 0.5 }}>
          {incident.timeline.map((e) => (
            <Stack
              key={`${e.ts}-${e.type}-${e.text}`}
              direction="row"
              sx={{ gap: 1, alignItems: 'center' }}
            >
              <Typography
                variant="body2"
                sx={{ minWidth: 70, fontVariantNumeric: 'tabular-nums' }}
              >
                {formatTime(e.ts)}
              </Typography>
              <Chip
                size="small"
                color={EVENT_COLORS[e.type]}
                label={Messages.rca.event[e.type]}
                sx={{ minWidth: 90 }}
              />
              <Typography variant="body2">
                {e.text}
                {e.actor ? ` (${e.actor})` : ''}
              </Typography>
            </Stack>
          ))}
        </Stack>
      </Section>
    </Stack>
  );
};

const involves = (incident: Incident, agent: string) =>
  incident.affectedAgents.includes(agent) ||
  incident.rootCause.entity === agent;

/** Incidents and their likely root cause; on an agent's page, only the ones that involve it. */
export const RcaTab: FC<{ agent?: string }> = ({ agent }) => {
  const [hours, setHours] = useState(DEFAULT_LOOKBACK_HOURS);
  const { data, error, isLoading, isFetching, refetch } = useIncidents(hours);
  const incidents = useMemo(
    () => (data?.incidents ?? []).filter((i) => !agent || involves(i, agent)),
    [data, agent]
  );

  const columns = useMemo<MRT_ColumnDef<Incident>[]>(
    () => [
      {
        accessorKey: 'status',
        header: Messages.rca.columns.status,
        size: 120,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Chip
            size="small"
            color={original.status === 'ongoing' ? 'error' : 'default'}
            label={Messages.rca.status[original.status]}
            data-testid={`ai-incident-status-${original.id}`}
          />
        ),
      },
      {
        accessorKey: 'started',
        header: Messages.rca.columns.started,
        size: 150,
        grow: false,
        enableGlobalFilter: false,
        Cell: ({ row: { original } }) => (
          <Stack>
            <Typography variant="body2">
              {formatTime(original.started)}
            </Typography>
            {original.resolved && (
              <Typography variant="caption" color="text.secondary">
                {Messages.rca.resolvedAt(formatTime(original.resolved))}
              </Typography>
            )}
          </Stack>
        ),
      },
      {
        accessorKey: 'title',
        header: Messages.rca.columns.incident,
        size: 320,
        grow: true,
      },
      {
        id: 'rootCause',
        accessorFn: ({ rootCause }) =>
          `${rootCause.layer} / ${rootCause.entity}`,
        header: Messages.rca.columns.rootCause,
        size: 260,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Stack>
            <Typography variant="body2">
              {original.rootCause.layer} / {original.rootCause.entity}
            </Typography>
            <Typography variant="caption" color="text.secondary">
              {original.rootCause.change ?? original.rootCause.signal}
            </Typography>
          </Stack>
        ),
      },
      {
        id: 'confidence',
        accessorFn: ({ rootCause }) => rootCause.confidence,
        header: Messages.rca.columns.confidence,
        size: 160,
        grow: false,
        Cell: ({ row: { original } }) => (
          <Chip
            size="small"
            variant="outlined"
            color={CONFIDENCE_COLORS[original.rootCause.confidence]}
            label={Messages.rca.confidence[original.rootCause.confidence]}
          />
        ),
      },
      ...(agent
        ? []
        : [
            {
              id: 'agents',
              accessorFn: ({ affectedAgents }: Incident) =>
                affectedAgents.join(', '),
              header: Messages.rca.columns.agents,
              size: 220,
              grow: false,
            },
          ]),
    ],
    [agent]
  );

  return (
    <Stack sx={{ gap: 2 }}>
      <Typography variant="body2" color="text.secondary">
        {Messages.rca.description}
      </Typography>
      <Stack direction="row" sx={{ gap: 2, alignItems: 'center' }}>
        <TextField
          select
          size="small"
          label={Messages.rca.lookback}
          value={hours}
          onChange={(e) => setHours(Number(e.target.value))}
          sx={{ width: 140 }}
          slotProps={{ htmlInput: { 'data-testid': 'ai-rca-hours' } }}
        >
          {LOOKBACK_HOURS.map((h) => (
            <MenuItem key={h} value={h}>
              {Messages.rca.hours(h)}
            </MenuItem>
          ))}
        </TextField>
        <Button
          variant="outlined"
          disabled={isFetching}
          onClick={() => refetch()}
          data-testid="ai-rca-refresh"
        >
          {Messages.rca.refresh}
        </Button>
      </Stack>
      {error && <GovernanceErrorAlert error={error} />}
      {!!data?.notes.length && (
        <Alert severity="info">
          {Messages.rca.notes} {data.notes.join('; ')}
        </Alert>
      )}
      <Table
        state={{ isLoading, showProgressBars: isFetching && !isLoading }}
        tableName="ai-agents-incidents"
        columns={columns}
        data={incidents}
        getRowId={({ id }) => id}
        noDataMessage={Messages.rca.empty(Messages.rca.hours(hours))}
        enableColumnActions={false}
        renderDetailPanel={({ row: { original } }) => (
          <IncidentDetails incident={original} />
        )}
      />
    </Stack>
  );
};
