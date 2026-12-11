import { type FC, useMemo, useState } from 'react';
import {
  Alert,
  Box,
  Chip,
  FormControlLabel,
  Skeleton,
  Stack,
  Switch,
  Typography,
  useTheme,
} from '@mui/material';
import { semanticTokensDark, semanticTokensLight } from '@percona/peak-ui';
import { useNavigate } from 'react-router-dom';
import { Page } from 'components/page';
import { useNodeCapacity } from 'hooks/api/useKubernetes';
import { Messages } from './NodeCapacity.messages';
import { NodeScatter } from './NodeScatter';
import {
  clustersOf,
  nodeDashboardUrl,
  summarize,
  visibleNodes,
} from './NodeCapacity.utils';

const NodeCapacity: FC = () => {
  const theme = useTheme();
  const navigate = useNavigate();
  const {
    data: nodes = [],
    isLoading,
    isError,
  } = useNodeCapacity({
    refetchInterval: 30000,
  });
  const [hidden, setHidden] = useState<Set<string>>(new Set());
  const [failingOnly, setFailingOnly] = useState(false);

  const clusters = useMemo(() => clustersOf(nodes), [nodes]);
  const colors = useMemo(() => {
    const palette = Object.values(
      (theme.palette.mode === 'light'
        ? semanticTokensLight
        : semanticTokensDark
      ).charts
    );
    return Object.fromEntries(
      clusters.map((c, i) => [c, palette[i % palette.length]])
    );
  }, [clusters, theme.palette.mode]);
  const maxPods = useMemo(
    () => Math.max(0, ...nodes.map((n) => n.pods)),
    [nodes]
  );
  const shown = visibleNodes(nodes, hidden, failingOnly);
  const s = summarize(shown);

  const toggle = (cluster: string) =>
    setHidden((prev) => {
      const next = new Set(prev);
      if (next.has(cluster)) {
        next.delete(cluster);
      } else {
        next.add(cluster);
      }
      return next;
    });

  return (
    <Page title={Messages.title}>
      <Stack spacing={2}>
        <Typography color="text.secondary">{Messages.intro}</Typography>
        {isError && <Alert severity="error">{Messages.fetchError}</Alert>}
        {isLoading && (
          <Skeleton
            variant="rounded"
            height={420}
            aria-label={Messages.loading}
          />
        )}
        {!isLoading && !isError && nodes.length === 0 && (
          <Alert severity="info">{Messages.empty}</Alert>
        )}
        {nodes.length > 0 && (
          <>
            <Stack
              direction="row"
              flexWrap="wrap"
              alignItems="center"
              useFlexGap
              gap={1}
            >
              {clusters.map((c) => (
                <Chip
                  key={c}
                  label={c}
                  onClick={() => toggle(c)}
                  variant={hidden.has(c) ? 'outlined' : 'filled'}
                  aria-pressed={!hidden.has(c)}
                  icon={
                    <Box
                      component="span"
                      sx={{
                        width: 10,
                        height: 10,
                        borderRadius: '50%',
                        bgcolor: colors[c],
                        opacity: hidden.has(c) ? 0.3 : 1,
                      }}
                    />
                  }
                />
              ))}
              <FormControlLabel
                sx={{ ml: 'auto' }}
                control={
                  <Switch
                    checked={failingOnly}
                    onChange={(_, v) => setFailingOnly(v)}
                  />
                }
                label={Messages.failingOnly}
              />
            </Stack>
            <Typography>
              {Messages.summary(s.shown, s.hot, s.failing, s.diskFull)}
            </Typography>
            {shown.length === 0 ? (
              <Alert severity="info">{Messages.noMatch}</Alert>
            ) : (
              <NodeScatter
                nodes={shown}
                colors={colors}
                maxPods={maxPods}
                onSelect={(n) => navigate(nodeDashboardUrl(n))}
              />
            )}
            <Typography variant="body2" color="text.secondary">
              {Messages.legendSize} · {Messages.legendFailing} ·{' '}
              {Messages.legendDisk}
            </Typography>
          </>
        )}
      </Stack>
    </Page>
  );
};

export default NodeCapacity;
