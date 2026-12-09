import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import PersonOutline from '@mui/icons-material/PersonOutline';
import VerifiedRounded from '@mui/icons-material/VerifiedRounded';
import type { FC } from 'react';
import type { CatalogApp } from '../Apps.data';
import { Messages } from '../Apps.messages';

export const Publisher: FC<{ app: CatalogApp }> = ({ app }) => {
  const community = app.source === 'community';

  return (
    <Stack
      direction="row"
      alignItems="center"
      gap={0.5}
      sx={{ color: 'text.secondary', minWidth: 0 }}
    >
      {community ? (
        <PersonOutline sx={{ fontSize: 14, color: 'warning.main' }} />
      ) : (
        <VerifiedRounded sx={{ fontSize: 14, color: 'primary.main' }} />
      )}
      <Typography variant="caption" noWrap>
        {community
          ? `${app.publisher} · ${Messages.card.notReviewed}`
          : app.publisher}
      </Typography>
    </Stack>
  );
};
