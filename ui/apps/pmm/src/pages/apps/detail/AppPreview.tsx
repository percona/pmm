import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { alpha } from '@mui/material/styles';
import type { FC } from 'react';
import type { CatalogApp } from '../Apps.data';

const ROWS = [
  ['success.main', 0.72],
  ['success.main', 0.58],
  ['warning.main', 0.66],
  ['success.main', 0.48],
  ['error.main', 0.62],
  ['success.main', 0.54],
] as const;

// Placeholder screens in the theme's colors, standing in for real screenshots.
const Screen: FC<{ caption: string; variant: 'list' | 'chart' }> = ({
  caption,
  variant,
}) => (
  <Stack gap={0.75} sx={{ minWidth: 0 }}>
    <Box
      sx={(theme) => ({
        aspectRatio: '16 / 10',
        borderRadius: 1,
        border: 1,
        borderColor: 'divider',
        bgcolor: 'background.default',
        p: 1.5,
        display: 'flex',
        flexDirection: 'column',
        gap: 1,
        overflow: 'hidden',
        '& .bar': {
          height: 8,
          borderRadius: 1,
          bgcolor: theme.palette.divider,
        },
      })}
    >
      <Stack direction="row" alignItems="center" gap={1}>
        <Box className="bar" sx={{ width: '34%' }} />
        <Box sx={{ flex: 1 }} />
        <Box
          sx={{
            width: 56,
            height: 16,
            borderRadius: 0.75,
            bgcolor: 'primary.main',
          }}
        />
      </Stack>
      {variant === 'list' ? (
        <Stack
          sx={{
            mt: 0.5,
            border: 1,
            borderColor: 'divider',
            borderRadius: 1,
            bgcolor: 'background.paper',
          }}
        >
          {ROWS.map(([color, width], index) => (
            <Stack
              key={index}
              direction="row"
              alignItems="center"
              gap={1}
              sx={{
                px: 1,
                py: 0.9,
                borderTop: index ? 1 : 0,
                borderColor: 'divider',
              }}
            >
              <Box
                sx={{
                  width: 7,
                  height: 7,
                  borderRadius: '50%',
                  bgcolor: color,
                }}
              />
              <Box className="bar" sx={{ width: `${width * 60}%` }} />
              <Box sx={{ flex: 1 }} />
              <Box className="bar" sx={{ width: '14%' }} />
            </Stack>
          ))}
        </Stack>
      ) : (
        <Box
          sx={(theme) => ({
            mt: 0.5,
            flex: 1,
            borderRadius: 1,
            border: 1,
            borderColor: 'divider',
            bgcolor: 'background.paper',
            display: 'flex',
            alignItems: 'flex-end',
            gap: 0.75,
            p: 1.25,
            '& span': {
              flex: 1,
              borderRadius: '3px 3px 0 0',
              bgcolor: alpha(theme.palette.primary.main, 0.75),
            },
          })}
        >
          {[40, 62, 35, 78, 54, 88, 66, 72].map((height, index) => (
            <span key={index} style={{ height: `${height}%` }} />
          ))}
        </Box>
      )}
    </Box>
    <Typography variant="caption" color="text.secondary">
      {caption}
    </Typography>
  </Stack>
);

export const AppPreview: FC<{ app: CatalogApp }> = ({ app }) => (
  <Box
    sx={{
      display: 'grid',
      gridTemplateColumns: { xs: '1fr', sm: '1fr 1fr' },
      gap: 1.5,
    }}
  >
    <Screen variant="list" caption={`${app.name} · main view`} />
    <Screen variant="chart" caption="Activity over the last 30 days" />
  </Box>
);
