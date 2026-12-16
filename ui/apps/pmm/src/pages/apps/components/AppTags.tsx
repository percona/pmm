import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DnsOutlined from '@mui/icons-material/DnsOutlined';
import type { FC, ReactNode } from 'react';
import { type CatalogApp, PRIVILEGE_LABELS } from '../Apps.data';

const Tag: FC<{ children: ReactNode; title?: string }> = ({
  children,
  title,
}) => (
  <Box
    title={title}
    sx={{
      display: 'inline-flex',
      alignItems: 'center',
      gap: 0.5,
      height: 22,
      px: 0.875,
      border: 1,
      borderColor: 'divider',
      borderRadius: 0.75,
      color: 'text.secondary',
      whiteSpace: 'nowrap',
    }}
  >
    <Typography variant="caption" sx={{ display: 'contents' }}>
      {children}
    </Typography>
  </Box>
);

export const AppTags: FC<{ app: CatalogApp }> = ({ app }) => (
  <Stack direction="row" flexWrap="wrap" gap={0.5}>
    {app.databases.map((db) => (
      <Tag key={db}>{db}</Tag>
    ))}
    {app.privilege === 'high' && (
      <Tag title={PRIVILEGE_LABELS.high[1]}>
        <DnsOutlined sx={{ fontSize: 13 }} />
        {PRIVILEGE_LABELS.high[0]}
      </Tag>
    )}
    {app.preview && <Tag>{app.preview}</Tag>}
  </Stack>
);
