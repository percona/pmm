import { FC, useCallback, useMemo, useState } from 'react';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import RefreshIcon from '@mui/icons-material/Refresh';
import { useSearchParams } from 'react-router-dom';
import { Page } from 'components/page';
import { AskPmm, AskRequest } from './ask/AskPmm';
import { RANGE_PRESETS, resolveWindow } from './home.utils';
import { NeedsAttention } from './needs-attention/NeedsAttention';
import { PinnedViews } from './pinned/PinnedViews';
import { TimeRangeSelect } from './TimeRangeSelect';

const DEFAULT_RANGE = '1h';

export const HomePage: FC = () => {
  const [searchParams, setSearchParams] = useSearchParams();
  const param = searchParams.get('range') ?? '';
  const range = RANGE_PRESETS.includes(param) ? param : DEFAULT_RANGE;
  const [now, setNow] = useState(() => new Date());
  const [request, setRequest] = useState<AskRequest | null>(null);

  const window = useMemo(() => resolveWindow(range, now), [range, now]);

  // Moves the Home's window to end now and returns that end, so an answer is asked and drawn over one window.
  const refreshWindow = useCallback(() => {
    const next = new Date();
    setNow(next);
    return next;
  }, []);

  const changeRange = (next: string) => {
    refreshWindow();
    setSearchParams(
      (prev) => {
        const params = new URLSearchParams(prev);
        params.set('range', next);
        return params;
      },
      { replace: true }
    );
  };

  const ask = useCallback(
    (prompt: string) =>
      setRequest((prev) => ({ id: (prev?.id ?? 0) + 1, prompt })),
    []
  );

  return (
    <Page title="Home" hideTitle>
      <Stack spacing={4}>
        <Stack
          direction="row"
          justifyContent="space-between"
          alignItems="center"
        >
          <Typography variant="h1">Home</Typography>
          <Stack direction="row" spacing={1}>
            <TimeRangeSelect value={range} onChange={changeRange} />
            <Button startIcon={<RefreshIcon />} onClick={() => refreshWindow()}>
              Refresh
            </Button>
          </Stack>
        </Stack>
        <Stack spacing={1}>
          <Typography variant="h2">Needs attention</Typography>
          <NeedsAttention onAsk={ask} />
        </Stack>
        <Stack spacing={1}>
          <Typography variant="h2">Pinned</Typography>
          <PinnedViews
            window={window}
            pageRange={range}
            refreshWindow={refreshWindow}
          />
        </Stack>
        <Stack spacing={1}>
          <Typography variant="h2">Ask PMM</Typography>
          <AskPmm
            pageRange={range}
            window={window}
            refreshWindow={refreshWindow}
            request={request}
          />
        </Stack>
      </Stack>
    </Page>
  );
};
