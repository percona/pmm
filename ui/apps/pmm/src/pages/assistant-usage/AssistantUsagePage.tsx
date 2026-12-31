import ArrowBack from '@mui/icons-material/ArrowBack';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import ToggleButton from '@mui/material/ToggleButton';
import ToggleButtonGroup from '@mui/material/ToggleButtonGroup';
import Typography from '@mui/material/Typography';
import { EmptyState, TimeSeriesChart } from '@percona/peak-ui';
import { Page } from 'components/page';
import { useUsage } from 'hooks/api/useAssistant';
import { ASSISTANT_SETTINGS_PATH } from 'lib/constants';
import { type FC, useMemo } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { OrgRole } from 'types/user.types';
import { DAY_MS } from 'webmcp/assistant/blocks/parseBlock';
import { LoadError } from 'webmcp/assistant/LoadError';
import { Section } from 'webmcp/assistant/Section';
import { formatTokens } from 'webmcp/assistant/usage/usage.utils';
import {
  DAY_RANGES,
  DAYS_PARAM,
  DEFAULT_DAYS,
  MODEL_COLUMNS,
  USER_COLUMNS,
} from './AssistantUsagePage.constants';
import { Messages } from './AssistantUsagePage.messages';
import { lastDays, toDailyTokens } from './AssistantUsagePage.utils';
import { UsageTable } from './UsageTable';
import { UsageTotals } from './UsageTotals';

const formatDay = new Intl.DateTimeFormat('en', {
  month: 'short',
  day: 'numeric',
  timeZone: 'UTC',
}).format;

const Usage: FC<{ days: number }> = ({ days }) => {
  const { from, to } = lastDays(days, new Date());
  const { data, error, isPending, refetch } = useUsage({ from, to });

  const dailyTokens = useMemo(
    () => [
      {
        label: Messages.tokens,
        data: toDailyTokens(data?.byDay ?? [], { from, to }),
        area: true,
      },
    ],
    [data, from, to]
  );
  const users = useMemo(
    () =>
      (data?.byUser ?? []).map(({ userId, login, usage }) => ({
        id: String(userId),
        name: userId === 0 ? Messages.serviceAccounts : login,
        usage,
      })),
    [data]
  );
  const models = useMemo(
    () =>
      (data?.byModel ?? []).map(({ model, usage }) => ({
        id: model,
        name: model,
        usage,
      })),
    [data]
  );

  if (error) {
    return (
      <LoadError message={Messages.failed} onRetry={() => void refetch()} />
    );
  }
  if (data?.total.requests === 0) {
    return (
      <EmptyState title={Messages.empty} description={Messages.emptyReason} />
    );
  }
  return (
    <Stack gap={3}>
      <UsageTotals total={data?.total} />
      <TimeSeriesChart
        title={Messages.perDay}
        series={dailyTokens}
        step={DAY_MS}
        from={Date.parse(from)}
        to={Date.parse(to)}
        timeZone="utc"
        valueFormatter={formatTokens}
        timeFormatter={formatDay}
        loading={isPending}
      />
      <Section title={Messages.byUser}>
        <UsageTable
          name="users"
          columns={USER_COLUMNS}
          rows={users}
          isLoading={isPending}
        />
      </Section>
      <Section title={Messages.byModel}>
        <UsageTable
          name="models"
          columns={MODEL_COLUMNS}
          rows={models}
          isLoading={isPending}
        />
      </Section>
    </Stack>
  );
};

export const AssistantUsagePage: FC = () => {
  const [searchParams, setSearchParams] = useSearchParams();
  const days =
    DAY_RANGES.find((days) => String(days) === searchParams.get(DAYS_PARAM)) ??
    DEFAULT_DAYS;

  const changeDays = (days: number) =>
    setSearchParams(
      (params) => {
        params.set(DAYS_PARAM, String(days));
        return params;
      },
      { replace: true }
    );

  return (
    <Page
      title={Messages.title}
      roles={[OrgRole.Admin]}
      topBar={
        <Button
          component={Link}
          to={ASSISTANT_SETTINGS_PATH}
          size="small"
          startIcon={<ArrowBack />}
          sx={{ alignSelf: 'flex-start' }}
        >
          {Messages.back}
        </Button>
      }
    >
      <Stack gap={3}>
        <Typography>{Messages.description}</Typography>
        <ToggleButtonGroup
          exclusive
          size="small"
          value={days}
          aria-label={Messages.range}
          onChange={(_, value: number | null) => {
            if (value) {
              changeDays(value);
            }
          }}
          // These fit on a narrow screen, where the theme stacks them with a media query: only another one overrides it.
          sx={{ flexDirection: { xs: 'row' } }}
        >
          {DAY_RANGES.map((value) => (
            <ToggleButton
              key={value}
              value={value}
              sx={{ textTransform: 'none' }}
            >
              {Messages.lastDays(value)}
            </ToggleButton>
          ))}
        </ToggleButtonGroup>
        <Usage days={days} />
      </Stack>
    </Page>
  );
};
