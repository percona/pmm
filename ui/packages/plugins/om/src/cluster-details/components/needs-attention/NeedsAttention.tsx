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

import type { ReactNode } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import Box from '@mui/material/Box';
import Chip from '@mui/material/Chip';
import Link from '@mui/material/Link';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import EventNoteOutlinedIcon from '@mui/icons-material/EventNoteOutlined';
import LightbulbOutlinedIcon from '@mui/icons-material/LightbulbOutlined';
import { StatusIcon } from '@percona/peak-ui';
import { Age } from '../../../components/Age';
import { OmError } from '../../../components/OmError';
import { Messages } from '../../ClusterDetails.messages';
import type {
  AttentionSeverity,
  ClusterAlert,
  ClusterEvent,
  Recommendation,
} from '../../ClusterDetails.types';

const { attention } = Messages;

/** How many of each a reader sees here; the rest are a link away. */
const SHOWN = 3;

const ALERT_ICON: Record<AttentionSeverity, 'error' | 'warning' | 'info'> = {
  critical: 'error',
  warning: 'warning',
  info: 'info',
};

const ALERTS_PAGE = '/alerting/status';
const ADVISORS_PAGE = '/advisors/insights';

const Section = ({
  title,
  count,
  link,
  children,
}: {
  title: string;
  count?: number;
  link?: { label: string; to: string };
  children: ReactNode;
}) => (
  <Box component="section" sx={{ minWidth: 0 }}>
    <Stack
      direction="row"
      alignItems="center"
      gap={1}
      sx={{ pb: 1, mb: 1, borderBottom: 1, borderColor: 'divider' }}
    >
      <Typography variant="overline" component="h3" color="text.secondary">
        {title}
      </Typography>
      {count !== undefined && <Chip size="small" label={count} />}
      {link && (
        <Link
          component={RouterLink}
          to={link.to}
          underline="hover"
          variant="body2"
          sx={{ ml: 'auto' }}
        >
          {link.label}
        </Link>
      )}
    </Stack>
    <Stack gap={1.5}>{children}</Stack>
  </Box>
);

const Item = ({
  icon,
  title,
  children,
}: {
  icon: ReactNode;
  title: ReactNode;
  children: ReactNode;
}) => (
  <Stack direction="row" gap={1.5} data-testid="om-attention-item">
    <Box sx={{ color: 'text.secondary', pt: 0.25 }}>{icon}</Box>
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="body2" fontWeight={500}>
        {title}
      </Typography>
      <Typography variant="body2" color="text.secondary" component="div">
        {children}
      </Typography>
    </Box>
  </Stack>
);

const Empty = ({ children }: { children: ReactNode }) => (
  <Typography variant="body2" color="text.secondary">
    {children}
  </Typography>
);

export const NeedsAttention = ({
  alerts,
  events,
  recommendations,
}: {
  alerts: { data?: ClusterAlert[]; isPending: boolean; error: Error | null };
  /** Without alerts: those are listed above them. */
  events: ClusterEvent[];
  recommendations: {
    data: Recommendation[];
    isPending: boolean;
    forbidden: boolean;
    error?: Error | null;
  };
}) => (
  <Paper
    variant="outlined"
    sx={{ p: 2, containerType: 'inline-size' }}
    data-testid="om-needs-attention"
  >
    <Typography variant="h6" component="h2" sx={{ mb: 2 }}>
      {attention.title}
    </Typography>
    {/* Split by the panel's width: beside the glance tiles it is too narrow for two columns. */}
    <Box
      sx={(theme) => ({
        display: 'grid',
        gap: 3,
        gridTemplateColumns: '1fr',
        ...(!recommendations.forbidden && {
          [theme.containerQueries.up('sm')]: { gridTemplateColumns: '1fr 1fr' },
        }),
      })}
    >
      <Stack gap={3}>
        <Section
          title={attention.alerts}
          count={alerts.data?.length}
          link={{ label: attention.allAlerts, to: ALERTS_PAGE }}
        >
          {alerts.isPending ? (
            <Skeleton />
          ) : alerts.error ? (
            <OmError
              placement="item"
              title={attention.alertsError}
              messages={alerts.error.message}
            />
          ) : alerts.data?.length ? (
            alerts.data.slice(0, SHOWN).map((alert) => (
              <Item
                key={alert.id}
                icon={
                  <StatusIcon
                    size="small"
                    severity={ALERT_ICON[alert.severity]}
                  />
                }
                title={alert.title}
              >
                {alert.entity} · {attention.firingSince}{' '}
                <Age value={alert.startsAt} />
              </Item>
            ))
          ) : (
            <Empty>{attention.noAlerts}</Empty>
          )}
        </Section>
        <Section title={attention.events} count={events.length}>
          {events.length ? (
            events.slice(0, SHOWN).map((event) => (
              <Item
                key={event.id}
                icon={<EventNoteOutlinedIcon fontSize="small" />}
                title={event.text}
              >
                {event.entity} · <Age value={event.at} /> · {event.source}
              </Item>
            ))
          ) : (
            <Empty>{attention.noEvents}</Empty>
          )}
        </Section>
      </Stack>
      {!recommendations.forbidden && (
        <Section
          title={attention.recommendations}
          count={
            recommendations.isPending ? undefined : recommendations.data.length
          }
          link={{ label: attention.allRecommendations, to: ADVISORS_PAGE }}
        >
          {recommendations.isPending ? (
            <Skeleton />
          ) : recommendations.error ? (
            <OmError
              placement="item"
              title={attention.recommendationsError}
              messages={recommendations.error.message}
            />
          ) : recommendations.data.length ? (
            recommendations.data.slice(0, SHOWN).map((recommendation) => (
              <Item
                key={recommendation.id}
                icon={<LightbulbOutlinedIcon fontSize="small" />}
                title={recommendation.title}
              >
                {recommendation.entity} · {recommendation.description}
                {recommendation.readMoreUrl && (
                  <Box>
                    <Link
                      href={recommendation.readMoreUrl}
                      target="_blank"
                      rel="noopener"
                      underline="hover"
                    >
                      {attention.readMore}
                    </Link>
                  </Box>
                )}
              </Item>
            ))
          ) : (
            <Empty>{attention.noRecommendations}</Empty>
          )}
        </Section>
      )}
    </Box>
  </Paper>
);
