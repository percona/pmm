import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha, useTheme } from '@mui/material/styles';
import AutoAwesomeOutlined from '@mui/icons-material/AutoAwesomeOutlined';
import DownloadOutlined from '@mui/icons-material/DownloadOutlined';
import type { FC } from 'react';
import type { CatalogApp } from '../Apps.data';
import { Messages } from '../Apps.messages';
import { AppIcon } from '../components/AppIcon';
import { AppTags } from '../components/AppTags';

const NODES = [
  [60, 70],
  [170, 40],
  [170, 110],
  [270, 30],
  [270, 85],
  [270, 140],
];
const LINKS = [
  [0, 1],
  [0, 2],
  [1, 3],
  [1, 4],
  [2, 5],
];

// Decorative replication diagram; the lagging link is drawn in the warning color.
const TopologyArt: FC = () => {
  const theme = useTheme();
  const main = theme.palette.primary.main;

  return (
    <Box
      component="svg"
      viewBox="0 0 330 170"
      aria-hidden
      sx={{
        width: 330,
        maxWidth: '100%',
        display: { xs: 'none', md: 'block' },
      }}
    >
      {LINKS.map(([from, to], index) => (
        <line
          key={`${from}-${to}`}
          x1={NODES[from][0]}
          y1={NODES[from][1]}
          x2={NODES[to][0]}
          y2={NODES[to][1]}
          stroke={index === 4 ? theme.palette.warning.main : alpha(main, 0.45)}
          strokeWidth={2}
          strokeDasharray={index === 4 ? '5 4' : undefined}
        />
      ))}
      {NODES.map(([x, y], index) => (
        <g key={`${x}-${y}`}>
          <circle
            cx={x}
            cy={y}
            r={index === 0 ? 18 : 13}
            fill={theme.palette.background.paper}
            stroke={main}
            strokeWidth={2}
          />
          <circle cx={x} cy={y} r={index === 0 ? 6 : 4} fill={main} />
        </g>
      ))}
      <text
        x={186}
        y={152}
        fontSize={11}
        fontFamily={theme.typography.fontFamily}
        fill={theme.palette.warning.main}
      >
        lag 42s
      </text>
    </Box>
  );
};

interface FeaturedAppProps {
  app: CatalogApp;
  onOpen: (app: CatalogApp) => void;
  onEnable: (app: CatalogApp) => void;
}

export const FeaturedApp: FC<FeaturedAppProps> = ({
  app,
  onOpen,
  onEnable,
}) => (
  <Card
    data-testid="featured-app"
    sx={(theme) => ({
      p: { xs: 2.5, md: 3 },
      display: 'flex',
      alignItems: 'center',
      gap: 3,
      backgroundImage: `linear-gradient(110deg, ${alpha(theme.palette.primary.main, 0.12)} 0%, ${alpha(theme.palette.primary.main, 0.03)} 55%, transparent 100%)`,
    })}
  >
    <Stack gap={1.5} sx={{ flex: 1, minWidth: 0 }}>
      <Stack
        direction="row"
        alignItems="center"
        gap={0.75}
        sx={{ color: 'primary.main' }}
      >
        <AutoAwesomeOutlined sx={{ fontSize: 16 }} />
        <Typography variant="caption" fontWeight={600} letterSpacing="0.04em">
          {Messages.featured.eyebrow.toUpperCase()}
        </Typography>
      </Stack>
      <Stack direction="row" gap={2} alignItems="center">
        <AppIcon app={app} size="large" />
        <div>
          <Typography variant="h4">{app.name}</Typography>
          <Typography variant="body1" color="text.secondary" sx={{ mt: 0.5 }}>
            {app.summary}
          </Typography>
        </div>
      </Stack>
      <AppTags app={app} />
      <Stack direction="row" gap={1} sx={{ mt: 0.5 }}>
        <Button
          variant="contained"
          startIcon={<DownloadOutlined />}
          onClick={() => onEnable(app)}
          disabled={app.state !== 'available'}
        >
          {Messages.actions.getApp}
        </Button>
        <Button variant="outlined" onClick={() => onOpen(app)}>
          {Messages.actions.view}
        </Button>
      </Stack>
    </Stack>
    <TopologyArt />
  </Card>
);
