import ArrowBack from '@mui/icons-material/ArrowBack';
import ArrowForward from '@mui/icons-material/ArrowForward';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import DriveFileRenameOutline from '@mui/icons-material/DriveFileRenameOutline';
import MoreVert from '@mui/icons-material/MoreVert';
import Refresh from '@mui/icons-material/Refresh';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import IconButton from '@mui/material/IconButton';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { useIsFetching, useQueryClient } from '@tanstack/react-query';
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
import { PINNED_BLOCK_QUERY_KEY, PinnedBlock } from './PinnedBlock';
import { Messages } from './pins.messages';

const MAX_TITLE = 80;

const moved = (pins: Pin[], from: number, to: number) => {
  const ids = pins.map(({ pinId }) => pinId);
  ids.splice(to, 0, ...ids.splice(from, 1));
  return ids;
};

const PinGrid: FC<{ pins: Pin[] }> = ({ pins }) => {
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

  return (
    <>
      <BlockGrid ref={gridRef} label={Messages.title}>
        {pins.map((pin) => (
          <Box component="li" key={pin.pinId} sx={{ minWidth: 0 }}>
            <PinnedBlock
              pin={pin}
              actions={
                <IconButton
                  size="small"
                  aria-label={Messages.actions(pin.title)}
                  aria-haspopup="menu"
                  onClick={({ currentTarget }) =>
                    setMenu({ anchor: currentTarget, pin })
                  }
                >
                  <MoreVert fontSize="inherit" />
                </IconButton>
              }
            />
          </Box>
        ))}
      </BlockGrid>
      <Menu
        open={!!menu}
        anchorEl={menu?.anchor}
        onClose={() => setMenu(undefined)}
      >
        <MenuItem onClick={choose(() => setRenaming(menu?.pin))}>
          <ListItemIcon>
            <DriveFileRenameOutline fontSize="small" />
          </ListItemIcon>
          <ListItemText>{Messages.rename}</ListItemText>
        </MenuItem>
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
          <ListItemText>{Messages.remove}</ListItemText>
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

// The blocks that the user pinned, with the data of now.
export const PinnedBlocks: FC = () => {
  const queryClient = useQueryClient();
  const { data: pins, error, refetch } = usePins();
  const isLoading = useIsFetching({ queryKey: PINNED_BLOCK_QUERY_KEY }) > 0;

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
      <PinGrid pins={pins} />
    ) : (
      <Typography variant="body2" color="text.secondary">
        {Messages.empty}
      </Typography>
    );
  };

  return (
    <Section
      title={Messages.title}
      action={
        !!pins?.length && (
          <Button
            size="small"
            startIcon={<Refresh />}
            loading={isLoading}
            loadingPosition="start"
            onClick={() =>
              void queryClient.invalidateQueries({
                queryKey: PINNED_BLOCK_QUERY_KEY,
              })
            }
          >
            {Messages.refresh}
          </Button>
        )
      }
    >
      {renderContent()}
    </Section>
  );
};
