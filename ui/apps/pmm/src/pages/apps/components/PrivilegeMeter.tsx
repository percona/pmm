import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { FC } from 'react';
import { type AppPrivilege, PRIVILEGE_LABELS } from '../Apps.data';

const LEVEL: Record<AppPrivilege, number> = { low: 1, medium: 2, high: 3 };
const COLOR: Record<AppPrivilege, string> = {
  low: 'success.main',
  medium: 'warning.main',
  high: 'error.main',
};

export const PrivilegeMeter: FC<{ privilege: AppPrivilege }> = ({
  privilege,
}) => {
  const [label, description] = PRIVILEGE_LABELS[privilege];

  return (
    <Stack gap={0.75}>
      <Stack direction="row" gap={0.5}>
        {[1, 2, 3].map((step) => (
          <Box
            key={step}
            sx={{
              height: 6,
              flex: 1,
              borderRadius: 3,
              bgcolor:
                step <= LEVEL[privilege] ? COLOR[privilege] : 'action.hover',
            }}
          />
        ))}
      </Stack>
      <Typography variant="body2">
        <Box component="span" fontWeight={500}>
          {label}.
        </Box>{' '}
        <Box component="span" color="text.secondary">
          {description}
        </Box>
      </Typography>
    </Stack>
  );
};
