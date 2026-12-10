import { FC, useCallback, useMemo, useState } from 'react';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import RefreshIcon from '@mui/icons-material/Refresh';
import { useSearchParams } from 'react-router-dom';
import { Page } from 'components/page';
import { AskPmm, AskRequest } from './ask/AskPmm';
import { RANGE_PRESETS, resolveWindow } from './home.utils';
import { NeedsAttention } from './needs-attention/NeedsAttention';
import { PinnedViews } from './pinned/PinnedViews';
import { StatusSummary } from './status/StatusSummary';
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
      <Stack spacing={3}>
        <Stack
          direction="row"
          justifyContent="space-between"
          alignItems="center"
        >
          <Typography variant="h4" component="h1">
            Home
          </Typography>
          <Stack direction="row" spacing={1} alignItems="center">
            <TimeRangeSelect value={range} onChange={changeRange} />
            <IconButton aria-label="Refresh" onClick={() => refreshWindow()}>
              <RefreshIcon />
            </IconButton>
          </Stack>
        </Stack>
        <StatusSummary now={window.to} />
        <AskPmm
          pageRange={range}
          window={window}
          refreshWindow={refreshWindow}
          request={request}
        />
        <NeedsAttention onAsk={ask} />
        <PinnedViews
          window={window}
          pageRange={range}
          refreshWindow={refreshWindow}
        />
      </Stack>
    </Page>
  );
};
