import OpenInFull from '@mui/icons-material/OpenInFull';
import Box from '@mui/material/Box';
import DialogContent from '@mui/material/DialogContent';
import IconButton from '@mui/material/IconButton';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { useTimezone } from 'hooks/utils/useTimezone';
import {
  type FC,
  type PropsWithChildren,
  type ReactNode,
  useId,
  useState,
} from 'react';
import { useLocation } from 'react-router-dom';
import { ItemBoundary } from '../ItemBoundary';
import { usePmmPagePath } from '../pmmPage';
import { BarsBlock } from './BarsBlock';
import { Messages } from './blocks.messages';
import type { BlockProps, BlockSnapshot, BlockType } from './blocks.types';
import { blockPage, formatPeriod } from './blocks.utils';
import { PathButton } from './PathLink';
import { PinButton } from './PinButton';
import { ProblemsBlock } from './ProblemsBlock';
import { QueryBlock } from './QueryBlock';
import { StatBlock } from './StatBlock';
import { TimeseriesBlock } from './TimeseriesBlock';
import { TopQueriesBlock } from './TopQueriesBlock';

export const BLOCK_CLASS = 'pmm-assistant-block';

const BlockBody: FC<BlockProps<BlockType>> = ({ snapshot, expanded }) => {
  switch (snapshot.type) {
    case 'timeseries':
      return <TimeseriesBlock snapshot={snapshot} expanded={expanded} />;
    case 'stat':
      return <StatBlock snapshot={snapshot} />;
    case 'bars':
      return <BarsBlock snapshot={snapshot} />;
    case 'top_queries':
      return <TopQueriesBlock snapshot={snapshot} expanded={expanded} />;
    case 'query':
      return <QueryBlock snapshot={snapshot} expanded={expanded} />;
    case 'problems':
      return <ProblemsBlock snapshot={snapshot} expanded={expanded} />;
  }
};

interface BlockCardProps extends PropsWithChildren {
  // Left out while there is no data; the children show in its place.
  snapshot?: BlockSnapshot;
  title?: string;
  // Under the period.
  note?: string;
  // In place of the button that pins the block.
  actions?: ReactNode;
}

// A block, drawn from the data that was read for it.
export const BlockCard: FC<BlockCardProps> = ({
  snapshot,
  title = snapshot?.title,
  note,
  actions,
  children,
}) => {
  const titleId = useId();
  const tabIndex = useMessageContentTabIndex();
  const timezone = useTimezone();
  const page = snapshot && blockPage(snapshot);
  const path = usePmmPagePath(page);
  const { key: locationKey } = useLocation();
  // Bound to the page it was opened on, so that a link inside closes it.
  const [enlargedOn, setEnlargedOn] = useState<string>();
  const close = () => setEnlargedOn(undefined);

  const caption = [
    snapshot && formatPeriod(snapshot, timezone, new Date()),
    note,
  ].map(
    (text) =>
      text && (
        <Typography
          key={text}
          variant="caption"
          color="text.secondary"
          component="p"
        >
          {text}
        </Typography>
      )
  );

  return (
    <Paper
      variant="outlined"
      role="group"
      className={BLOCK_CLASS}
      aria-labelledby={titleId}
      data-testid={`assistant-block-${snapshot?.type ?? 'empty'}`}
      sx={{
        p: 1.5,
        minWidth: 0,
        // The chat bubble spaces the text of Markdown paragraphs and lists.
        '&& :is(p, ul, ol, li)': { m: 0, p: 0 },
      }}
    >
      <Stack gap={1.5}>
        <Stack direction="row" alignItems="flex-start" gap={0.5}>
          <Box sx={{ flex: 1, minWidth: 0 }}>
            <Typography
              id={titleId}
              variant="subtitle2"
              component="p"
              sx={{ overflowWrap: 'anywhere' }}
            >
              {title}
            </Typography>
            {caption}
          </Box>
          {snapshot && (
            <Tooltip title={Messages.enlarge}>
              <IconButton
                size="small"
                aria-label={Messages.enlarge}
                tabIndex={tabIndex}
                onClick={() => setEnlargedOn(locationKey)}
              >
                <OpenInFull fontSize="inherit" />
              </IconButton>
            </Tooltip>
          )}
          {page && path && (
            <PathButton label={page.label} path={path} tabIndex={tabIndex} />
          )}
          {actions ??
            // Problems are always those of now, and the Home lists them.
            (snapshot && snapshot.type !== 'problems' && (
              <PinButton snapshot={snapshot} tabIndex={tabIndex} />
            ))}
        </Stack>
        {snapshot ? (
          // A block that can't be drawn keeps its title and its buttons.
          <ItemBoundary>
            <BlockBody snapshot={snapshot} />
          </ItemBoundary>
        ) : (
          children
        )}
      </Stack>
      {snapshot && (
        <Dialog
          open={enlargedOn === locationKey}
          onClose={close}
          maxWidth="lg"
          fullWidth
        >
          <DialogTitle onClose={close} sx={{ pr: 7 }}>
            {title}
          </DialogTitle>
          <DialogContent>
            <Stack gap={2}>
              <Stack direction="row" alignItems="center" gap={0.5}>
                <div>{caption}</div>
                {page && path && <PathButton label={page.label} path={path} />}
              </Stack>
              <BlockBody snapshot={snapshot} expanded />
            </Stack>
          </DialogContent>
        </Dialog>
      )}
    </Paper>
  );
};
