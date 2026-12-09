import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha } from '@mui/material/styles';
import DownloadOutlined from '@mui/icons-material/DownloadOutlined';
import StarRounded from '@mui/icons-material/StarRounded';
import type { FC, MouseEvent, ReactNode } from 'react';
import type { CatalogApp } from '../Apps.data';
import { Messages } from '../Apps.messages';
import { AppStatusChip } from './AppStatusChip';
import { AppIcon } from './AppIcon';
import { AppTags } from './AppTags';
import { Publisher } from './Publisher';

interface AppCardProps {
  app: CatalogApp;
  onOpen: (app: CatalogApp) => void;
  onEnable: (app: CatalogApp) => void;
}

const stop =
  (action: () => void) =>
  (event: MouseEvent): void => {
    event.stopPropagation();
    action();
  };

const CardAction: FC<AppCardProps> = ({ app, onOpen, onEnable }) => {
  let action: ReactNode = null;

  if (app.state === 'enabled') {
    action = (
      <Button variant="outlined" size="small" onClick={stop(() => onOpen(app))}>
        {Messages.actions.open}
      </Button>
    );
  } else if (app.state === 'disabled') {
    action = (
      <Button
        variant="outlined"
        size="small"
        onClick={stop(() => onEnable(app))}
      >
        {Messages.actions.enable}
      </Button>
    );
  } else if (app.state === 'available') {
    action = (
      <Button
        variant="outlined"
        size="small"
        startIcon={<DownloadOutlined />}
        onClick={stop(() => onEnable(app))}
      >
        {Messages.actions.get}
      </Button>
    );
  } else {
    action = (
      <Typography variant="caption" color="text.secondary">
        {Messages.card.youRun}
      </Typography>
    );
  }

  return action;
};

export const AppCard: FC<AppCardProps> = (props) => {
  const { app, onOpen } = props;
  const dim = app.state === 'incompatible';

  return (
    <Card
      role="link"
      tabIndex={0}
      aria-label={app.name}
      data-testid={`app-card-${app.slug}`}
      onClick={() => onOpen(app)}
      onKeyDown={(event) => event.key === 'Enter' && onOpen(app)}
      sx={(theme) => ({
        p: 2,
        display: 'flex',
        flexDirection: 'column',
        gap: 1.5,
        cursor: 'pointer',
        opacity: dim ? 0.72 : 1,
        transition: theme.transitions.create(['border-color', 'box-shadow']),
        '&:hover, &:focus-visible': {
          outline: 'none',
          borderColor: alpha(theme.palette.primary.main, 0.5),
          boxShadow: `0 0 0 3px ${alpha(theme.palette.primary.main, 0.08)}`,
        },
      })}
    >
      <Stack direction="row" gap={1.5} alignItems="flex-start">
        <AppIcon app={app} />
        <Box sx={{ minWidth: 0, flex: 1 }}>
          <Typography variant="body1" fontWeight={600} noWrap>
            {app.name}
          </Typography>
          <Publisher app={app} />
        </Box>
        <AppStatusChip app={app} />
      </Stack>
      <Typography
        variant="body2"
        color="text.secondary"
        sx={{
          display: '-webkit-box',
          WebkitLineClamp: 2,
          WebkitBoxOrient: 'vertical',
          overflow: 'hidden',
          minHeight: '2lh',
        }}
      >
        {app.summary}
      </Typography>
      <AppTags app={app} />
      <Stack
        direction="row"
        alignItems="center"
        gap={1}
        sx={{
          mt: 'auto',
          pt: 1.5,
          borderTop: 1,
          borderColor: 'divider',
          minHeight: 46,
        }}
      >
        <Typography
          variant="caption"
          color="text.secondary"
          sx={{ fontFamily: 'monospace' }}
        >
          v{app.version}
          {app.state === 'available' && app.size ? ` · ${app.size}` : ''}
        </Typography>
        <Stack
          direction="row"
          alignItems="center"
          gap={0.25}
          sx={{ color: 'text.secondary' }}
        >
          <StarRounded sx={{ fontSize: 14, color: 'warning.main' }} />
          <Typography variant="caption">{app.rating.toFixed(1)}</Typography>
        </Stack>
        <Box sx={{ flex: 1 }} />
        <CardAction {...props} />
      </Stack>
    </Card>
  );
};
