import AutoAwesome from '@mui/icons-material/AutoAwesome';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import { useAlertmanagerAlerts } from 'hooks/api/useAlertmanagerAlerts';
import { useInvestigations } from 'hooks/api/useAssistant';
import { usePrometheusAlertRules } from 'hooks/api/usePrometheusAlertRules';
import { type FC, useMemo, useState } from 'react';
import { LoadError } from 'webmcp/assistant/LoadError';
import { useInvestigateAlerts } from 'webmcp/assistant/problems/useInvestigateAlerts';
import { Section } from 'webmcp/assistant/Section';
import { FiringAlertItem } from './FiringAlertItem';
import { Messages } from './FiringAlerts.messages';
import {
  findSighting,
  firingAlerts,
  type FiringAlert,
} from './FiringAlerts.utils';

const REFRESH_MS = 30_000;
const MAX_SELECTED = 10;
// The most rules that PMM Server takes in one search.
const MAX_RULES = 100;
const MAX_INVESTIGATIONS = 100;

const AlertPicker: FC<{ alerts: FiringAlert[]; max: number }> = ({
  alerts,
  max,
}) => {
  const investigate = useInvestigateAlerts();
  const [expanded, setExpanded] = useState(false);
  const [selectedIds, setSelectedIds] = useState(new Set<string>());
  const ruleUids = [
    ...new Set(alerts.flatMap(({ subject }) => subject.ruleUid ?? [])),
  ]
    .slice(0, MAX_RULES)
    .sort();
  const { data: saved } = useInvestigations(
    { alertRuleUids: ruleUids, pageSize: MAX_INVESTIGATIONS },
    { enabled: ruleUids.length > 0 }
  );

  // An alert that ended since it was selected is not in the list any more.
  const selected = alerts.filter(({ id }) => selectedIds.has(id));
  const isFull = selected.length >= MAX_SELECTED;
  const shown = alerts.filter(
    ({ id }, i) => expanded || i < max || selectedIds.has(id)
  );

  const toggle = (id: string) => {
    const next = new Set(selected.map((alert) => alert.id));
    if (!next.delete(id)) {
      next.add(id);
    }
    setSelectedIds(next);
  };

  return (
    <Stack gap={1} alignItems="flex-start">
      <Typography variant="body2" color="text.secondary">
        {Messages.description}
      </Typography>
      <Box
        component="ul"
        sx={{ m: 0, p: 0, listStyle: 'none', alignSelf: 'stretch' }}
      >
        {shown.map(({ id, subject }) => (
          <FiringAlertItem
            key={id}
            alert={subject}
            sighting={findSighting(subject, saved?.investigations ?? [])}
            checked={selectedIds.has(id)}
            disabled={isFull && !selectedIds.has(id)}
            onToggle={() => toggle(id)}
          />
        ))}
      </Box>
      {alerts.length > max && (
        <Button size="small" onClick={() => setExpanded(!expanded)}>
          {expanded ? Messages.showLess : Messages.showAll(alerts.length)}
        </Button>
      )}
      {isFull && (
        <Typography variant="caption" color="text.secondary" role="status">
          {Messages.limit(MAX_SELECTED)}
        </Typography>
      )}
      <Button
        variant="contained"
        startIcon={<AutoAwesome />}
        disabled={selected.length === 0}
        onClick={() => {
          investigate(selected.map(({ subject }) => subject));
          setSelectedIds(new Set());
        }}
      >
        {Messages.investigate(selected.length)}
      </Button>
    </Stack>
  );
};

// The alerts that fire now, to investigate one or several of them in one question.
export const FiringAlerts: FC<{ max: number }> = ({ max }) => {
  const {
    data: rules,
    error,
    refetch,
  } = usePrometheusAlertRules({ refetchInterval: REFRESH_MS });
  // Without it the list still shows the alerts, also the silenced ones.
  const { data: silencedAlerts, isPending } = useAlertmanagerAlerts({
    refetchInterval: REFRESH_MS,
  });
  const alerts = useMemo(
    () => firingAlerts(rules, silencedAlerts),
    [rules, silencedAlerts]
  );

  const renderContent = () => {
    if (!rules && error) {
      return (
        <LoadError message={Messages.failed} onRetry={() => void refetch()} />
      );
    }
    if (!rules || isPending) {
      return (
        <Skeleton
          variant="rounded"
          height={96}
          role="status"
          aria-label={Messages.loading}
        />
      );
    }
    return alerts.length > 0 ? (
      <AlertPicker alerts={alerts} max={max} />
    ) : (
      <EmptyState size="small" title={Messages.empty} />
    );
  };

  return <Section title={Messages.title}>{renderContent()}</Section>;
};
