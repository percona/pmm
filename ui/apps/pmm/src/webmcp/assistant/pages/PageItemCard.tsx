import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Paper from '@mui/material/Paper';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { useQuery } from '@tanstack/react-query';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC, ReactNode } from 'react';
import { BlockCard } from '../blocks/BlockCard';
import { formatTime } from '../blocks/blocks.utils';
import { NoDataError } from '../blocks/loadBlock';
import { hasFixedPeriod } from '../blocks/toBlockInput';
import { InvestigationText } from '../investigations/InvestigationText';
import { usePageBlockQuery } from './pageBlockQuery';
import {
  isPageText,
  type PageBlock,
  type PageRange,
  type PageText,
} from './pageContent';
import { hasOwnPeriod, itemName, type PageItem } from './pageEdits';
import { Messages } from './pages.messages';

export const PageTextCard: FC<{ item: PageText; actions?: ReactNode }> = ({
  item: { text, written_at },
  actions,
}) => {
  const timezone = useTimezone();

  return (
    <Paper variant="outlined" sx={{ px: 2, py: 1 }}>
      <Stack direction="row" alignItems="flex-start" gap={1}>
        <Box sx={{ flex: 1, minWidth: 0 }}>
          <InvestigationText>{text}</InvestigationText>
          <Typography
            variant="caption"
            component="p"
            color="text.secondary"
            sx={{ mb: 0.5 }}
          >
            {Messages.written(formatTime(written_at, timezone, new Date()))}
          </Typography>
        </Box>
        {actions}
      </Stack>
    </Paper>
  );
};

interface PageBlockCardProps {
  item: PageBlock;
  range: PageRange;
  until?: string;
  actions: ReactNode;
}

const noteOf = (item: PageBlock, until?: string) => {
  if (item.type === 'problems') {
    return Messages.alwaysNow;
  }
  // Every period of a shared page is fixed, and the card shows it.
  if (until || !hasOwnPeriod(item)) {
    return undefined;
  }
  return hasFixedPeriod({ period_to: item.period_to })
    ? Messages.fixedPeriod
    : Messages.ownPeriod;
};

const PageBlockCard: FC<PageBlockCardProps> = ({
  item,
  range,
  until,
  actions,
}) => {
  const blockQuery = usePageBlockQuery(range, until);
  const { data, error } = useQuery(blockQuery(item));
  const title = itemName(item);

  const renderState = () => {
    if (!error) {
      return (
        <Skeleton
          variant="rounded"
          height={120}
          role="status"
          aria-label={Messages.loadingBlock(title)}
        />
      );
    }
    return error instanceof NoDataError ? (
      <Typography variant="body2" color="text.secondary">
        {Messages.noData}
      </Typography>
    ) : (
      <Alert severity="error" sx={{ overflowWrap: 'anywhere' }}>
        {Messages.blockFailed(error.message)}
      </Alert>
    );
  };

  return (
    <BlockCard
      title={title}
      // Older data would pass for the data of now.
      snapshot={error ? undefined : data}
      note={noteOf(item, until)}
      actions={actions}
    >
      {renderState()}
    </BlockCard>
  );
};

interface PageItemCardProps extends Omit<PageBlockCardProps, 'item'> {
  item: PageItem;
}

export const PageItemCard: FC<PageItemCardProps> = ({ item, ...props }) =>
  isPageText(item) ? (
    <PageTextCard item={item} actions={props.actions} />
  ) : (
    <PageBlockCard item={item} {...props} />
  );
