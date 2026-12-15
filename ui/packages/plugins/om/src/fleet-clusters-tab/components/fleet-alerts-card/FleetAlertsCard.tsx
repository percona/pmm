/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import ArrowForwardIcon from '@mui/icons-material/ArrowForward';
import NotificationsActiveOutlinedIcon from '@mui/icons-material/NotificationsActiveOutlined';
import NotificationsOutlinedIcon from '@mui/icons-material/NotificationsOutlined';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { useOmAlertRules, useOmFiringAlerts } from '../../../alertHooks';
import { ALERT_SEVERITIES } from '../../../alertSeverity';
import type { OmClusterRow } from '../../../types';
import { FIRED_ALERTS_PAGE } from '../../../constants';
import { Messages } from '../../FleetClustersTab.messages';
import {
  ALERT_RULE_TEMPLATES_PATH,
  ALERT_RULES_LIST_PATH,
  FIRING_TONE,
  SEVERITY_COLOR,
} from './FleetAlertsCard.constants';
import {
  ruleKinds,
  summarizeFiring,
  summarizeRules,
} from './FleetAlertsCard.utils';
import { FleetCard, FleetCardLine, SplitBar } from '../fleet-card';

const { alertsCard } = Messages;

/** The firing alerts on the fleet's members, or why there are none. */
export const FleetAlertsCard = ({ rows }: { rows: OmClusterRow[] }) => {
  const alerts = useOmFiringAlerts();
  const firing = alerts.data
    ? summarizeFiring(alerts.data, rows, alerts.dataUpdatedAt)
    : undefined;
  const rules = useOmAlertRules(firing?.firing === 0);
  const ruled =
    firing?.firing === 0 && rules.data
      ? summarizeRules(rules.data, rows)
      : undefined;

  let count: ReactNode;
  let label: ReactNode = null;
  let lines: ReactNode[] = [];
  let link: { to: string; text: string } | undefined;
  const worst =
    firing &&
    ALERT_SEVERITIES.find((severity) => firing.bySeverity[severity] > 0);

  if (firing && firing.firing > 0) {
    count = firing.firing;
    label = alertsCard.firing(firing.firing);
    lines = [
      alertsCard.onClusters(firing.clusters),
      ruleKinds(firing.fromTemplates, firing.custom),
      firing.lastHour > 0 && alertsCard.lastHour(firing.lastHour),
    ];
    link = { to: FIRED_ALERTS_PAGE, text: alertsCard.reviewAlerts };
  } else if (alerts.isLoadingError || rules.isLoadingError) {
    lines = [alertsCard.unavailable];
  } else if (ruled && ruled.rules > 0) {
    count = 0;
    label = alertsCard.firing(0);
    lines = [
      alertsCard.rulesWatching(ruled.rules, ruled.clusters),
      ruleKinds(ruled.fromTemplates, ruled.custom),
    ];
    link = { to: ALERT_RULES_LIST_PATH, text: alertsCard.openRules };
  } else if (ruled) {
    count = '–';
    label = alertsCard.noRules;
    lines = [alertsCard.noRulesHint, alertsCard.noRulesDetail];
    link = { to: ALERT_RULE_TEMPLATES_PATH, text: alertsCard.createRules };
  } else {
    count = <Skeleton width={40} />;
  }

  return (
    <FleetCard
      title={alertsCard.title}
      icon={
        worst ? (
          <NotificationsActiveOutlinedIcon
            fontSize="small"
            sx={{ color: FIRING_TONE[worst] }}
          />
        ) : (
          <NotificationsOutlinedIcon fontSize="small" color="action" />
        )
      }
      testId="om-fleet-alerts-card"
      action={
        link && (
          <Button
            size="small"
            component={RouterLink}
            to={link.to}
            endIcon={<ArrowForwardIcon />}
          >
            {link.text}
          </Button>
        )
      }
    >
      {count !== undefined && (
        <Stack direction="row" alignItems="baseline" gap={1}>
          <Typography
            variant="h4"
            component="span"
            color={worst ? FIRING_TONE[worst] : undefined}
          >
            {count}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {label}
          </Typography>
        </Stack>
      )}
      {firing && worst && (
        <SplitBar
          segments={ALERT_SEVERITIES.map((severity) => ({
            key: severity,
            count: firing.bySeverity[severity],
            color: SEVERITY_COLOR[severity],
            label: alertsCard.severities[severity](firing.bySeverity[severity]),
          }))}
        />
      )}
      <Stack gap={0.5}>
        {lines.filter(Boolean).map((line) => (
          <FleetCardLine key={String(line)}>{line}</FleetCardLine>
        ))}
      </Stack>
    </FleetCard>
  );
};
