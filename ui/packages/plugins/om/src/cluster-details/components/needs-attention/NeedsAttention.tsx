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
import Link from '@mui/material/Link';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import EventNoteOutlinedIcon from '@mui/icons-material/EventNoteOutlined';
import LightbulbOutlinedIcon from '@mui/icons-material/LightbulbOutlined';
import { Chip, StatusIcon } from '@percona/peak-ui';
import type { ClusterEvent } from '../../../cluster-events';
import { Age } from '../../../components/Age';
import { OmError } from '../../../components/OmError';
import { EVENTS_SECTION_ID } from '../../ClusterDetails.constants';
import { ADVISORS_PAGE, FIRED_ALERTS_PAGE } from '../../../constants';
import { SHOWN, ALERT_ICON } from './NeedsAttention.constants';
import { Messages } from '../../ClusterDetails.messages';
import type {
  ClusterAlert,
  HostFinding,
  Recommendation,
} from '../../ClusterDetails.types';
import { focusEventsHeading } from './NeedsAttention.utils';
import { SectionHeader } from '../section-header';

const { attention } = Messages;

const Section = ({
  title,
  count,
  link,
  children,
}: {
  title: string;
  count?: number;
  link?:
    | { label: string; to: string }
    | { label: string; href: string; onClick?: () => void };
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
          component={'href' in link ? 'a' : RouterLink}
          {...('href' in link
            ? { href: link.href, onClick: link.onClick }
            : { to: link.to })}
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
  findings,
  events,
  recommendations,
}: {
  alerts: { data?: ClusterAlert[]; isPending: boolean; error: Error | null };
  findings: HostFinding[];
  /** Without alerts: those are listed above them. */
  events: ClusterEvent[];
  recommendations: {
    data: Recommendation[];
    /** Checks whose newest result says they could not run. */
    notRun: number;
    isPending: boolean;
    /** The reader's role may not read advisor results. */
    forbidden: boolean;
    error?: Error | null;
  };
}) => (
  <Paper
    variant="outlined"
    sx={{ p: 2, containerType: 'inline-size' }}
    data-testid="om-needs-attention"
  >
    <SectionHeader title={attention.title} />
    {/* Split by the panel's width: beside the glance tiles it is too narrow for two columns. */}
    <Box
      sx={(theme) => ({
        display: 'grid',
        gap: 3,
        gridTemplateColumns: '1fr',
        [theme.containerQueries.up('sm')]: { gridTemplateColumns: '1fr 1fr' },
      })}
    >
      <Stack gap={3}>
        <Section
          title={attention.alerts}
          count={alerts.data?.length}
          link={{ label: attention.allAlerts, to: FIRED_ALERTS_PAGE }}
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
        {findings.length > 0 && (
          <Section title={attention.findings} count={findings.length}>
            {findings.slice(0, SHOWN).map((finding) => (
              <Item
                key={finding.id}
                icon={
                  <StatusIcon
                    size="small"
                    severity={ALERT_ICON[finding.severity]}
                  />
                }
                title={finding.title}
              >
                {finding.detail}
              </Item>
            ))}
          </Section>
        )}
        <Section
          title={attention.events}
          count={events.length}
          link={{
            label: attention.allEvents,
            href: `#${EVENTS_SECTION_ID}`,
            onClick: focusEventsHeading,
          }}
        >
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
      <Section
        title={attention.recommendations}
        count={
          recommendations.isPending || recommendations.forbidden
            ? undefined
            : recommendations.data.length
        }
        link={
          recommendations.forbidden
            ? undefined
            : { label: attention.allRecommendations, to: ADVISORS_PAGE }
        }
      >
        {recommendations.forbidden ? (
          <Empty>{attention.recommendationsForbidden}</Empty>
        ) : recommendations.isPending ? (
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
        ) : recommendations.notRun > 0 ? (
          <Empty>{attention.checksNotRun(recommendations.notRun)}</Empty>
        ) : (
          <Empty>{attention.noRecommendations}</Empty>
        )}
      </Section>
    </Box>
  </Paper>
);
