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
import NotificationsOutlinedIcon from '@mui/icons-material/NotificationsOutlined';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Divider from '@mui/material/Divider';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { useOmAlertRules, useOmFiringAlerts } from '../../../alertHooks';
import type { OmClusterRow } from '../../../types';
import { Messages } from '../../FleetClustersTab.messages';
import {
  ALERT_RULE_TEMPLATES_PATH,
  ALERT_RULES_LIST_PATH,
  FIRED_ALERTS_PATH,
} from './FleetAlertsCard.constants';
import {
  ruleKinds,
  summarizeFiring,
  summarizeRules,
} from './FleetAlertsCard.utils';

const { alertsCard } = Messages;

const Line = ({ children }: { children: ReactNode }) => (
  <Typography variant="body2" color="text.secondary">
    {children}
  </Typography>
);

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

  if (firing && firing.firing > 0) {
    count = firing.firing;
    label = alertsCard.firing(firing.firing);
    lines = [
      alertsCard.onClusters(firing.clusters),
      ruleKinds(firing.fromTemplates, firing.custom),
      firing.lastHour > 0 && alertsCard.lastHour(firing.lastHour),
    ];
    link = { to: FIRED_ALERTS_PATH, text: alertsCard.reviewAlerts };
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
    <Paper
      variant="outlined"
      sx={{ p: 2, width: { xs: '100%', md: 1 / 3 }, minWidth: 320 }}
      data-testid="om-fleet-alerts-card"
    >
      <Stack gap={1.5}>
        <Stack direction="row" justifyContent="space-between">
          <Typography variant="overline" color="text.secondary">
            {alertsCard.title}
          </Typography>
          <NotificationsOutlinedIcon fontSize="small" color="action" />
        </Stack>
        {count !== undefined && (
          <Stack direction="row" alignItems="baseline" gap={1}>
            <Typography variant="h4" component="span">
              {count}
            </Typography>
            <Typography variant="body2" color="text.secondary">
              {label}
            </Typography>
          </Stack>
        )}
        <Stack gap={0.5}>
          {lines.filter(Boolean).map((line) => (
            <Line key={String(line)}>{line}</Line>
          ))}
        </Stack>
        {link && (
          <>
            <Divider />
            <Box>
              <Button
                size="small"
                component={RouterLink}
                to={link.to}
                endIcon={<ArrowForwardIcon />}
              >
                {link.text}
              </Button>
            </Box>
          </>
        )}
      </Stack>
    </Paper>
  );
};
