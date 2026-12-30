import Refresh from '@mui/icons-material/Refresh';
import Button from '@mui/material/Button';
import Link from '@mui/material/Link';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useIsFetching } from '@tanstack/react-query';
import { Page } from 'components/page';
import { useSettings } from 'contexts/settings';
import { usePins } from 'hooks/api/useAssistant';
import { useProblems } from 'hooks/api/useProblems';
import { PMM_NEW_NAV_GRAFANA_PATH, PMM_NEW_NAV_HOME_URL } from 'lib/constants';
import { type FC, useState } from 'react';
import {
  Link as RouterLink,
  Navigate,
  useSearchParams,
} from 'react-router-dom';
import { PinnedBlocks } from 'webmcp/assistant/pins/PinnedBlocks';
import { PINNED_BLOCK_QUERY_KEY } from 'webmcp/assistant/pins/usePinnedData';
import { NeedsAttention } from 'webmcp/assistant/problems/NeedsAttention';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { AskBox } from './ask/AskBox';
import { HOME_RANGES, type HomeRange, RANGE_PARAM } from './HomePage.constants';
import { Messages } from './HomePage.messages';
import { StatusTiles } from './status/StatusTiles';
import { TimeRangeSelect } from './TimeRangeSelect';

const MAX_PROBLEMS = 5;

const Home: FC = () => {
  const [searchParams, setSearchParams] = useSearchParams();
  const range = HOME_RANGES.find(
    (range) => range === searchParams.get(RANGE_PARAM)
  );
  // The numbers and the pins all end here, so that they can be compared.
  const [end, setEnd] = useState(() => new Date());
  const available = useAssistantAvailable();
  const problems = useProblems({ enabled: true });
  const pins = usePins();
  const pinsLoading = useIsFetching({ queryKey: PINNED_BLOCK_QUERY_KEY });

  const changeRange = (range?: HomeRange) => {
    setEnd(new Date());
    setSearchParams(
      (params) => {
        if (range) {
          params.set(RANGE_PARAM, range);
        } else {
          params.delete(RANGE_PARAM);
        }
        return params;
      },
      { replace: true }
    );
  };

  const refresh = () => {
    setEnd(new Date());
    void problems.refetch();
    void pins.refetch();
  };

  return (
    <Page title={Messages.title} hideTitle surface="canvas">
      <Stack gap={3}>
        <Stack
          direction="row"
          flexWrap="wrap"
          alignItems="center"
          justifyContent="space-between"
          gap={2}
        >
          <div>
            <Typography variant="h2">{Messages.title}</Typography>
            <Link
              component={RouterLink}
              to={PMM_NEW_NAV_HOME_URL}
              variant="body2"
            >
              {Messages.dashboard}
            </Link>
          </div>
          <Stack
            direction="row"
            flexWrap="wrap"
            alignItems="center"
            columnGap={2}
            rowGap={1}
          >
            <TimeRangeSelect range={range} onChange={changeRange} />
            <Button
              startIcon={<Refresh />}
              loading={
                problems.isFetching || pins.isFetching || pinsLoading > 0
              }
              loadingPosition="start"
              onClick={refresh}
            >
              {Messages.refresh}
            </Button>
          </Stack>
        </Stack>
        <StatusTiles end={end} />
        <Paper variant="outlined" sx={{ p: 2 }}>
          <AskBox />
        </Paper>
        <Paper variant="outlined" sx={{ p: 2 }}>
          <NeedsAttention visible max={MAX_PROBLEMS} canAsk={!!available} />
        </Paper>
        <Paper variant="outlined" sx={{ p: 2 }}>
          <PinnedBlocks range={range} end={end} />
        </Paper>
      </Stack>
    </Page>
  );
};

export const HomePage: FC = () => {
  const { settings } = useSettings();

  // What needs attention comes from the MCP endpoint. LandingRedirect sends nobody back here while it is off.
  return settings && !settings.mcpEnabled ? (
    <Navigate to={PMM_NEW_NAV_GRAFANA_PATH} replace />
  ) : (
    <Home />
  );
};
