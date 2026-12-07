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
import HistoryIcon from '@mui/icons-material/History';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { type ReactNode, useMemo } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { isExtensionsUnavailable } from '../../../api';
import { CATEGORY_COLOR, type EventCategory } from '../../../cluster-events';
import { OM_ROUTE_AUTOMATIONS } from '../../../constants';
import { formatAge } from '../../../format';
import { WINDOWED_RUN_LIMIT } from '../../../inventory';
import {
  useOmBootstrapRuns,
  useOmInventoryRuns,
  useOmInventoryServices,
} from '../../../inventoryHooks';
import type { OmClusterRow } from '../../../types';
import { useOmBase } from '../../../useOmBase';
import { Messages } from '../../FleetClustersTab.messages';
import { FleetCard, FleetCardLine as Line } from '../fleet-card';
import {
  CATEGORY_ORDER,
  INSTALL_RUN_LIMIT,
  NO_INSTALLS,
} from './FleetEventsCard.constants';
import { summarizeFleetEvents } from './FleetEventsCard.utils';

const { eventsCard } = Messages;

/** The week's events split by category, as a bar and its legend. */
const CategorySplit = ({
  byCategory,
}: {
  byCategory: Partial<Record<EventCategory, number>>;
}) => {
  const categories = CATEGORY_ORDER.filter((category) => byCategory[category]);
  if (categories.length === 0) {
    return null;
  }
  return (
    <Stack gap={0.75}>
      <Stack direction="row" gap={0.375} sx={{ height: 6 }} aria-hidden>
        {categories.map((category) => (
          <Box
            key={category}
            sx={{
              flexGrow: byCategory[category],
              minWidth: 6,
              borderRadius: 0.5,
              bgcolor: CATEGORY_COLOR[category],
            }}
          />
        ))}
      </Stack>
      <Stack direction="row" flexWrap="wrap" columnGap={1.5} rowGap={0.5}>
        {categories.map((category) => (
          <Stack key={category} direction="row" alignItems="center" gap={0.75}>
            <Box
              sx={{
                width: 8,
                height: 8,
                borderRadius: 0.25,
                bgcolor: CATEGORY_COLOR[category],
              }}
            />
            <Typography variant="caption" color="text.secondary">
              {eventsCard.categories[category](byCategory[category] ?? 0)}
            </Typography>
          </Stack>
        ))}
      </Stack>
    </Stack>
  );
};

/** What happened to the fleet's clusters this week, from the om inventory. */
export const FleetEventsCard = ({ rows }: { rows: OmClusterRow[] }) => {
  const omBase = useOmBase();
  const scans = useOmInventoryRuns({
    period: 'week',
    limit: WINDOWED_RUN_LIMIT,
  });
  const inventoryServices = useOmInventoryServices();
  const installs = useOmBootstrapRuns(INSTALL_RUN_LIMIT);
  const failed = [scans, inventoryServices].find(
    (query) => query.isLoadingError
  );
  const installRuns =
    installs.data ?? (installs.isLoadingError ? NO_INSTALLS : undefined);
  const now = scans.dataUpdatedAt;

  const summary = useMemo(
    () =>
      scans.data && inventoryServices.data && installRuns
        ? summarizeFleetEvents(rows, {
            scans: scans.data,
            inventoryServices: inventoryServices.data,
            installs: installRuns,
            now,
          })
        : undefined,
    [rows, scans.data, inventoryServices.data, installRuns, now]
  );

  let body: ReactNode;
  let action: ReactNode;
  if (failed) {
    body = (
      <Line>
        {isExtensionsUnavailable(failed.error)
          ? eventsCard.needsExtensions
          : eventsCard.unavailable}
      </Line>
    );
  } else if (summary) {
    const { latest, scansCutShortAt, installsCutShortAt } = summary;
    body = (
      <>
        <Stack direction="row" alignItems="baseline" gap={1}>
          <Typography variant="h4" component="span">
            {summary.events}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {eventsCard.events(summary.events, summary.clusters)}
          </Typography>
        </Stack>
        <CategorySplit byCategory={summary.byCategory} />
        <Stack gap={0.5}>
          {summary.failingMembers > 0 && (
            <Line color="warning.main">
              {eventsCard.failingMembers(summary.failingMembers)}
            </Line>
          )}
          {summary.pendingRestart > 0 && (
            <Line color="warning.main">
              {eventsCard.pendingRestart(summary.pendingRestart)}
            </Line>
          )}
          {latest && (
            <Line>
              {eventsCard.latest(
                latest.cluster,
                latest.text,
                formatAge(latest.at, now)
              )}
            </Line>
          )}
          {installs.isLoadingError && (
            <Typography variant="caption" color="text.secondary">
              {eventsCard.installsUnavailable}
            </Typography>
          )}
          {installsCutShortAt && (
            <Typography variant="caption" color="text.secondary">
              {eventsCard.installsCutShort(
                INSTALL_RUN_LIMIT,
                formatAge(installsCutShortAt, now)
              )}
            </Typography>
          )}
          {scansCutShortAt && (
            <Typography variant="caption" color="text.secondary">
              {eventsCard.scansCutShort(
                WINDOWED_RUN_LIMIT,
                formatAge(scansCutShortAt, now)
              )}
            </Typography>
          )}
        </Stack>
      </>
    );
    action = (
      <Button
        size="small"
        component={RouterLink}
        to={`${omBase}/${OM_ROUTE_AUTOMATIONS}?tab=scans&period=week`}
        endIcon={<ArrowForwardIcon />}
      >
        {eventsCard.openScanHistory}
      </Button>
    );
  } else {
    body = <Skeleton width={40} height={42} />;
  }

  return (
    <FleetCard
      title={eventsCard.title}
      icon={<HistoryIcon fontSize="small" color="action" />}
      testId="om-fleet-events-card"
      action={action}
    >
      {body}
    </FleetCard>
  );
};
