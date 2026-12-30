import ArticleOutlined from '@mui/icons-material/ArticleOutlined';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import type { FC } from 'react';
import { PathLink } from '../blocks/PathLink';
import { Messages } from './pages.messages';

// A page that an answer made or changed.
export const PageCard: FC<{ title: string; path: string }> = ({
  title,
  path,
}) => {
  const tabIndex = useMessageContentTabIndex();

  return (
    <Paper variant="outlined" sx={{ p: 1.5 }}>
      <Stack direction="row" gap={1.5}>
        <ArticleOutlined color="action" />
        <Stack alignItems="flex-start" sx={{ minWidth: 0 }}>
          <Typography
            variant="subtitle2"
            component="p"
            sx={{ overflowWrap: 'anywhere' }}
          >
            {title}
          </Typography>
          <PathLink path={path} variant="caption" tabIndex={tabIndex}>
            {Messages.open}
          </PathLink>
        </Stack>
      </Stack>
    </Paper>
  );
};
