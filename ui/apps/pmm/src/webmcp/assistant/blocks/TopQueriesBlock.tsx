import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import type { FC } from 'react';
import { Messages } from './blocks.messages';
import type { BlockProps } from './blocks.types';
import { formatValue, qanPath } from './blocks.utils';
import { PathLink } from './PathLink';
import { QueryText } from './QueryText';

export const TopQueriesBlock: FC<BlockProps<'top_queries'>> = ({
  snapshot,
  expanded = false,
}) => {
  const messageTabIndex = useMessageContentTabIndex();
  const {
    orderBy,
    data: { queries, total },
  } = snapshot;
  const max = Math.max(...queries.map((query) => query[orderBy]));

  return (
    <>
      <Stack
        component="ol"
        gap={1.5}
        sx={{ m: 0, p: 0, listStyle: 'none', minWidth: 0 }}
      >
        {queries.map((query) => (
          <li key={query.queryid}>
            <PathLink
              path={qanPath(snapshot, query.queryid)}
              tabIndex={expanded ? undefined : messageTabIndex}
            >
              <QueryText maxLines={expanded ? undefined : 2}>
                {query.fingerprint || query.queryid}
              </QueryText>
            </PathLink>
            <Box
              aria-hidden
              sx={{
                height: 4,
                my: 0.5,
                borderRadius: 1,
                bgcolor: 'primary.main',
                width: max > 0 ? `${(query[orderBy] / max) * 100}%` : 0,
              }}
            />
            <Typography variant="caption" color="text.secondary">
              {Messages.queryNumbers(
                formatValue(query.load),
                formatValue(query.latency, 's'),
                formatValue(query.count)
              )}
            </Typography>
          </li>
        ))}
      </Stack>
      {total > queries.length && (
        <Typography variant="caption" color="text.secondary" component="p">
          {Messages.topQueries(queries.length, total)}
        </Typography>
      )}
    </>
  );
};
