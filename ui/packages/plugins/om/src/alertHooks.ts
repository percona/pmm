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

import { useQuery } from '@tanstack/react-query';
import { grafanaRequest } from './api';
import { SNAPSHOT_POLL_MS } from './topologyHooks';
import type { OmAlertRuleGroup, OmFiringAlert } from './types';

/** Firing alerts only: no silenced or inhibited ones. */
export const FIRING_ALERTS_PATH =
  '/alertmanager/grafana/api/v2/alerts?active=true&silenced=false&inhibited=false';

export const ALERT_RULES_PATH = '/prometheus/grafana/api/v1/rules';

/** Every alert firing in Grafana right now. */
export function useOmFiringAlerts() {
  return useQuery<OmFiringAlert[]>({
    queryKey: ['om', 'alerts'],
    queryFn: () => grafanaRequest<OmFiringAlert[]>(FIRING_ALERTS_PATH),
    refetchInterval: SNAPSHOT_POLL_MS,
    refetchIntervalInBackground: true,
  });
}

/** Every alert rule in Grafana, fetched only while `enabled`. */
export function useOmAlertRules(enabled: boolean) {
  return useQuery<OmAlertRuleGroup[]>({
    queryKey: ['om', 'alertRules'],
    queryFn: async () => {
      const { data } = await grafanaRequest<{
        data: { groups: OmAlertRuleGroup[] };
      }>(ALERT_RULES_PATH);
      return data.groups;
    },
    enabled,
    refetchInterval: SNAPSHOT_POLL_MS,
    refetchIntervalInBackground: true,
  });
}
