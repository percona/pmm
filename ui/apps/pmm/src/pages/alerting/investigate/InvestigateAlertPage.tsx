import Alert from '@mui/material/Alert';
import AlertTitle from '@mui/material/AlertTitle';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import { HttpStatusCode, isAxiosError } from 'axios';
import { Page } from 'components/page';
import { useAlertRule, useAlertStateChanges } from 'hooks/api/useAlertRule';
import { useInvestigations } from 'hooks/api/useAssistant';
import { Unavailable } from 'pages/home/ask/AskBox';
import type { FC } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { PrometheusAlertRuleItem } from 'types/alerting.types';
import { PathLink } from 'webmcp/assistant/blocks/PathLink';
import { InvestigationList } from 'webmcp/assistant/investigations/InvestigationList';
import { LoadError } from 'webmcp/assistant/LoadError';
import { alertSubject, isActive } from 'webmcp/assistant/problems/alerts.utils';
import { Section } from 'webmcp/assistant/Section';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { createAlertRuleViewUrl } from '../status/table/AlertStatusTable.utils';
import { AlertCard } from './AlertCard';
import { Messages } from './InvestigateAlertPage.messages';
import {
  endedAlert,
  matchesTarget,
  parseTarget,
  type AlertTarget,
} from './InvestigateAlertPage.utils';

const REFRESH_MS = 30_000;
const MAX_INVESTIGATIONS = 5;

const Loading: FC = () => (
  <Skeleton
    variant="rounded"
    height={240}
    role="status"
    aria-label={Messages.loading}
  />
);

const SavedInvestigations: FC<{ serviceName: string }> = ({ serviceName }) => {
  const { data } = useInvestigations({
    serviceName,
    pageSize: MAX_INVESTIGATIONS,
  });

  return (
    !!data?.investigations.length && (
      <Section title={Messages.investigations(serviceName)}>
        <InvestigationList investigations={data.investigations} />
      </Section>
    )
  );
};

const RuleAlerts: FC<{
  rule: PrometheusAlertRuleItem;
  target: AlertTarget;
}> = ({ rule, target }) => {
  const available = useAssistantAvailable();
  const active = (rule.alerts ?? []).filter(({ state }) => isActive(state));
  const matching = active.filter((alert) => matchesTarget(alert, target));
  const hasEnded = matching.length === 0;
  const { data: changes = [], isLoading } = useAlertStateChanges(
    target.ruleUid,
    { enabled: hasEnded }
  );
  const alerts = hasEnded
    ? [endedAlert(rule, target, changes)]
    : matching.map((alert) => alertSubject(rule, alert));
  const [{ serviceName }] = alerts;
  const isOneService = alerts.every((a) => a.serviceName === serviceName);

  return (
    <Stack gap={3}>
      <Typography variant="body2">
        <PathLink path={createAlertRuleViewUrl(target.ruleUid)}>
          {Messages.openRule}
        </PathLink>
      </Typography>
      {available === false && (
        <Alert severity="info">
          <AlertTitle>{Messages.unavailable}</AlertTitle>
          <Unavailable />
        </Alert>
      )}
      {alerts.length > 1 && (
        <Typography>{Messages.several(alerts.length)}</Typography>
      )}
      {isLoading ? (
        <Loading />
      ) : (
        alerts.map((alert, i) => <AlertCard key={i} alert={alert} />)
      )}
      {hasEnded && active.length > 0 && (
        <Section title={Messages.others}>
          <Stack gap={2}>
            {active.map((alert, i) => (
              <AlertCard key={i} alert={alertSubject(rule, alert)} />
            ))}
          </Stack>
        </Section>
      )}
      {available && serviceName && isOneService && (
        <SavedInvestigations serviceName={serviceName} />
      )}
    </Stack>
  );
};

// Where the link in an alert's notification leads, which asks the assistant nothing until the user chooses to.
export const InvestigateAlertPage: FC = () => {
  const [searchParams] = useSearchParams();
  const target = parseTarget(searchParams);
  const {
    data: rule,
    error,
    refetch,
  } = useAlertRule(target?.ruleUid ?? '', {
    enabled: !!target,
    refetchInterval: REFRESH_MS,
  });
  const isForbidden =
    isAxiosError(error) && error.response?.status === HttpStatusCode.Forbidden;

  const renderContent = () => {
    if (!target) {
      return (
        <EmptyState
          title={Messages.invalid}
          description={Messages.invalidReason}
        />
      );
    }
    if (rule === null || isForbidden) {
      return (
        <EmptyState
          title={Messages.notFound}
          description={Messages.notFoundReason}
        />
      );
    }
    if (rule) {
      return <RuleAlerts rule={rule} target={target} />;
    }
    return error ? (
      <LoadError message={Messages.failed} onRetry={() => void refetch()} />
    ) : (
      <Loading />
    );
  };

  return (
    <Page title={rule?.name ?? Messages.title} surface="canvas">
      {renderContent()}
    </Page>
  );
};
