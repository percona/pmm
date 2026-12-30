import ArrowBack from '@mui/icons-material/ArrowBack';
import ArrowForward from '@mui/icons-material/ArrowForward';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import DriveFileRenameOutline from '@mui/icons-material/DriveFileRenameOutline';
import MoreVert from '@mui/icons-material/MoreVert';
import Box from '@mui/material/Box';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import {
  useDeletePin,
  usePins,
  useRenamePin,
  useReorderPins,
} from 'hooks/api/useAssistant';
import { type FC, useRef, useState } from 'react';
import type { Pin } from 'types/assistant.types';
import { BlockGrid } from '../blocks/BlockGrid';
import { LoadError } from '../LoadError';
import { RenameDialog } from '../RenameDialog';
import { Section } from '../Section';
import type { PinPeriod } from './loadPin';
import { PinnedBlock } from './PinnedBlock';
import { PinnedPage } from './PinnedPage';
import { Messages } from './pins.messages';

const MAX_TITLE = 80;

const moved = (pins: Pin[], from: number, to: number) => {
  const ids = pins.map(({ pinId }) => pinId);
  ids.splice(to, 0, ...ids.splice(from, 1));
  return ids;
};

interface PinGridProps {
  pins: Pin[];
  period: PinPeriod;
}

const PinGrid: FC<PinGridProps> = ({ pins, period }) => {
  const gridRef = useRef<HTMLUListElement>(null);
  const [menu, setMenu] = useState<{ anchor: HTMLElement; pin: Pin }>();
  const [renaming, setRenaming] = useState<Pin>();
  const { mutate: rename, isPending: isRenaming } = useRenamePin();
  const { mutate: reorder, isPending: isReordering } = useReorderPins();
  const { mutate: remove } = useDeletePin();
  const position = pins.findIndex(({ pinId }) => pinId === menu?.pin.pinId);

  const choose = (action: () => void) => () => {
    setMenu(undefined);
    action();
  };

  const renderActions = (pin: Pin) => (
    <IconButton
      size="small"
      aria-label={Messages.actions(pin.title)}
      aria-haspopup="menu"
      onClick={({ currentTarget }) => setMenu({ anchor: currentTarget, pin })}
    >
      <MoreVert fontSize="inherit" />
    </IconButton>
  );

  return (
    <>
      <BlockGrid ref={gridRef} label={Messages.title}>
        {pins.map((pin) => (
          <Box component="li" key={pin.pinId} sx={{ minWidth: 0 }}>
            {pin.page ? (
              <PinnedPage
                page={pin.page}
                actions={renderActions(pin)}
                {...period}
              />
            ) : (
              <PinnedBlock pin={pin} actions={renderActions(pin)} {...period} />
            )}
          </Box>
        ))}
      </BlockGrid>
      <Menu
        open={!!menu}
        anchorEl={menu?.anchor}
        onClose={() => setMenu(undefined)}
      >
        {/* A page has its name from its own page. */}
        {menu && !menu.pin.page && (
          <MenuItem onClick={choose(() => setRenaming(menu.pin))}>
            <ListItemIcon>
              <DriveFileRenameOutline fontSize="small" />
            </ListItemIcon>
            <ListItemText>{Messages.rename}</ListItemText>
          </MenuItem>
        )}
        <MenuItem
          disabled={position < 1 || isReordering}
          onClick={choose(() => reorder(moved(pins, position, position - 1)))}
        >
          <ListItemIcon>
            <ArrowBack fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.moveEarlier}</ListItemText>
        </MenuItem>
        <MenuItem
          disabled={position === pins.length - 1 || isReordering}
          onClick={choose(() => reorder(moved(pins, position, position + 1)))}
        >
          <ListItemIcon>
            <ArrowForward fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.moveLater}</ListItemText>
        </MenuItem>
        <MenuItem
          onClick={choose(() => {
            if (menu) {
              remove(menu.pin.pinId, {
                // The button of the menu is gone with the pin.
                onSuccess: () => gridRef.current?.focus(),
              });
            }
          })}
        >
          <ListItemIcon>
            <DeleteOutline fontSize="small" color="error" />
          </ListItemIcon>
          <ListItemText>{Messages.unpin}</ListItemText>
        </MenuItem>
      </Menu>
      {renaming && (
        <RenameDialog
          title={Messages.renameTitle}
          name={renaming.title}
          maxLength={MAX_TITLE}
          isPending={isRenaming}
          onRename={(title) =>
            rename(
              { pinId: renaming.pinId, title },
              { onSuccess: () => setRenaming(undefined) }
            )
          }
          onClose={() => setRenaming(undefined)}
        />
      )}
    </>
  );
};

// The blocks and pages that the user pinned, with the data of the period.
export const PinnedBlocks: FC<PinPeriod> = (period) => {
  const { data: pins, error, refetch } = usePins();

  const renderContent = () => {
    if (!pins) {
      return error ? (
        <LoadError message={Messages.failed} onRetry={() => void refetch()} />
      ) : (
        <Skeleton
          variant="rounded"
          height={120}
          role="status"
          aria-label={Messages.loading}
        />
      );
    }
    return pins.length > 0 ? (
      <PinGrid pins={pins} period={period} />
    ) : (
      <Typography variant="body2" color="text.secondary">
        {Messages.empty}
      </Typography>
    );
  };

  return <Section title={Messages.title}>{renderContent()}</Section>;
};
