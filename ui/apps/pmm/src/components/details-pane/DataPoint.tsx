import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { Tooltip } from '@percona/peak-ui';
import InfoOutlinedIcon from '@mui/icons-material/InfoOutlined';
import { FC, PropsWithChildren } from 'react';
import Box from '@mui/material/Box';
import Divider from '@mui/material/Divider';
import Grid, { GridProps } from '@mui/material/Grid';
import UnavailableText from 'components/unavailable-text';

// Text between backticks in a tooltip renders as code, such as a setting or column name.
const renderTooltip = (text: string) =>
  text.split(/`([^`]+)`/).map((part, i) =>
    i % 2 ? (
      <Box
        key={i}
        component="code"
        sx={{ fontFamily: 'Roboto Mono, monospace' }}
      >
        {part}
      </Box>
    ) : (
      part
    )
  );

interface Props extends PropsWithChildren {
  title: string;
  subtitle?: string;
  tooltip?: string;
  // When set, the data point renders as a Grid item; otherwise as a plain Stack
  // (for callers that do their own grid layout).
  size?: GridProps['size'];
}

const DataPoint: FC<Props> = ({ title, subtitle, tooltip, size, children }) => {
  const content = (
    <>
      <span>
        <Stack direction="row" alignItems="center" gap={0.5}>
          <Typography variant="body1" fontFamily="Poppins" fontWeight="600">
            {title}
          </Typography>
          {tooltip && (
            <Tooltip title={renderTooltip(tooltip)} arrow>
              <IconButton
                size="small"
                sx={{ color: 'text.secondary' }}
                aria-label={tooltip.replace(/`/g, '')}
              >
                <InfoOutlinedIcon />
              </IconButton>
            </Tooltip>
          )}
        </Stack>
        {subtitle && (
          <Typography
            variant="body2"
            fontFamily="Roboto Mono, monospace"
            fontWeight="400"
            color="text.secondary"
            ml={1}
          >
            {subtitle}
          </Typography>
        )}
      </span>
      <Box py={1.5}>{children || <UnavailableText />}</Box>
      <Divider sx={{ mt: 'auto' }} />
    </>
  );

  return size !== undefined ? (
    <Grid
      size={size}
      sx={{
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
      }}
    >
      {content}
    </Grid>
  ) : (
    <Stack height="100%">{content}</Stack>
  );
};

export default DataPoint;
