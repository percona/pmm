import Box from '@mui/material/Box';
import { alpha } from '@mui/material/styles';
import type { FC } from 'react';
import type { CatalogApp } from '../Apps.data';

interface AppIconProps {
  app: CatalogApp;
  size?: 'small' | 'medium' | 'large';
}

const SIZES = {
  small: { box: 32, icon: 18, radius: 1 },
  medium: { box: 44, icon: 24, radius: 1.25 },
  large: { box: 64, icon: 34, radius: 1.75 },
};

export const AppIcon: FC<AppIconProps> = ({ app, size = 'medium' }) => {
  const { box, icon, radius } = SIZES[size];
  const Icon = app.icon;
  const community = app.source === 'community';

  return (
    <Box
      aria-hidden
      sx={(theme) => ({
        width: box,
        height: box,
        flex: 'none',
        display: 'grid',
        placeItems: 'center',
        borderRadius: radius,
        color: community ? theme.palette.text.secondary : 'primary.main',
        backgroundColor: community
          ? theme.palette.action.hover
          : alpha(theme.palette.primary.main, 0.1),
      })}
    >
      <Icon sx={{ fontSize: icon }} />
    </Box>
  );
};
