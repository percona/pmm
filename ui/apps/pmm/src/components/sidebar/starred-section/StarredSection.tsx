import {
  type Announcements,
  DndContext,
  type DragEndEvent,
  type DragStartEvent,
  KeyboardCode,
  KeyboardSensor,
  type Modifier,
  PointerSensor,
  type UniqueIdentifier,
  useSensor,
  useSensors,
} from '@dnd-kit/core';
import {
  SortableContext,
  sortableKeyboardCoordinates,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable';
import DeleteOutlineOutlined from '@mui/icons-material/DeleteOutlineOutlined';
import EditOffOutlined from '@mui/icons-material/EditOffOutlined';
import EditOutlined from '@mui/icons-material/EditOutlined';
import Box from '@mui/material/Box';
import Collapse from '@mui/material/Collapse';
import IconButton from '@mui/material/IconButton';
import List from '@mui/material/List';
import Paper from '@mui/material/Paper';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import visuallyHidden from '@mui/utils/visuallyHidden';
import { StarIcon, Tooltip } from '@percona/peak-ui';
import { NAV_SECTIONS } from 'contexts/navigation/navigation.constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, type KeyboardEvent, useRef, useState } from 'react';
import type { NavItem } from 'types/navigation.types';
import { drawerTransition } from '../drawer/Drawer.styles';
import SidebarNavItem from '../nav-item/SidebarNavItem';
import ReorderHandle from './ReorderHandle';
import SortableNavItem from './SortableNavItem';
import { Messages } from './StarredSection.messages';
import { getStyles } from './StarredSection.styles';
import { useStarredOrder } from './useStarredOrder';

const HEADING = NAV_SECTIONS.starred;
const INSTRUCTIONS_ID = `${HEADING.id}-reorder-help`;

// How far the pointer travels before a press becomes a drag, so a click stays
// a click.
const DRAG_DISTANCE = 4;

// Enter stays with the handle's menu, so only Space picks an entry up.
const KEYBOARD_CODES = {
  start: [KeyboardCode.Space],
  cancel: [KeyboardCode.Esc],
  end: [KeyboardCode.Space, KeyboardCode.Enter, KeyboardCode.Tab],
};

const handleId = (item: NavItem) => `${item.id}-reorder`;
const removeId = (item: NavItem) => `${item.id}-remove`;

interface Props {
  items: NavItem[];
  onReorder: (ids: string[]) => void;
  onRemove: (id: string) => Promise<void>;
  activeItem?: NavItem;
  drawerOpen: boolean;
  onItemClick?: () => void;
}

// The dashboards the user starred in Grafana. A button on the heading turns
// the entries into rows to reorder or remove, and back into links.
const StarredSection: FC<Props> = ({
  items,
  onReorder,
  onRemove,
  activeItem,
  drawerOpen,
  onItemClick,
}) => {
  const theme = useTheme();
  const styles = getStyles(theme);
  const [ordered, reorder] = useStarredOrder(items, onReorder);
  const [editing, setEditing] = useState(false);
  const [announcement, setAnnouncement] = useState('');
  // How far up and down the dragged row can go, while one is.
  const [dragRange, setDragRange] = useState<{
    min: number;
    max: number;
  } | null>(null);
  // Where the dragged entry was last announced: a drag starts over the entry's
  // own place, which would talk over the pick-up.
  const announcedOver = useRef<UniqueIdentifier | null>(null);
  const listRef = useRef<HTMLUListElement>(null);
  const toggleRef = useRef<HTMLButtonElement>(null);
  const focusEmptyNote = useRef(false);
  const empty = !items.length;
  const canReorder = items.length > 1;
  const transition = drawerTransition(theme, drawerOpen);

  if (editing && (!drawerOpen || empty)) {
    setEditing(false);
  }

  const move = (from: number, to: number) => {
    reorder(from, to);
    setAnnouncement(
      Messages.moved(ordered[from].text ?? '', to + 1, ordered.length)
    );
  };

  const sensors = useSensors(
    useSensor(PointerSensor, {
      activationConstraint: { distance: DRAG_DISTANCE },
    }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
      keyboardCodes: KEYBOARD_CODES,
    })
  );

  const position = (id: UniqueIdentifier) =>
    ordered.findIndex((item) => item.id === id) + 1;
  const nameOf = (id: UniqueIdentifier) =>
    ordered.find((item) => item.id === id)?.text ?? '';

  const announcements: Announcements = {
    onDragStart: ({ active }) => {
      announcedOver.current = active.id;
      return Messages.pickedUp(
        nameOf(active.id),
        position(active.id),
        ordered.length
      );
    },
    onDragOver: ({ active, over }) => {
      if (!over || over.id === announcedOver.current) {
        return undefined;
      }

      announcedOver.current = over.id;
      return Messages.moved(
        nameOf(active.id),
        position(over.id),
        ordered.length
      );
    },
    onDragEnd: ({ active, over }) =>
      Messages.dropped(
        nameOf(active.id),
        position(over?.id ?? active.id),
        ordered.length
      ),
    onDragCancel: ({ active }) =>
      Messages.cancelled(
        nameOf(active.id),
        position(active.id),
        ordered.length
      ),
  };

  // Keeps the dragged row upright and within the first and last rows.
  const restrictToRows: Modifier = ({ transform }) => ({
    ...transform,
    x: 0,
    y: dragRange
      ? Math.min(Math.max(transform.y, dragRange.min), dragRange.max)
      : transform.y,
  });

  const handleDragStart = ({ active }: DragStartEvent) => {
    const rows = Array.from(
      listRef.current?.querySelectorAll('[data-item-id]') ?? [],
      (row) => row.getBoundingClientRect()
    );
    const own = rows[ordered.findIndex(({ id }) => id === active.id)];

    setDragRange({
      min: rows[0].top - own.top,
      max: rows[rows.length - 1].bottom - own.bottom,
    });
  };

  const handleDragEnd = ({ active, over }: DragEndEvent) => {
    const from = ordered.findIndex(({ id }) => id === active.id);
    const to = ordered.findIndex(({ id }) => id === over?.id);

    setDragRange(null);

    if (to !== -1 && to !== from) {
      reorder(from, to);
    }
  };

  const stopEditing = () => {
    setEditing(false);
    setAnnouncement('');
  };

  const handleKeyDown = (event: KeyboardEvent) => {
    // Mid-drag, Escape is left to reach dnd-kit, which cancels the drag.
    if (!editing || event.key !== 'Escape' || dragRange) {
      return;
    }

    event.stopPropagation();
    stopEditing();
    // The handle that had focus goes away with editing.
    toggleRef.current?.focus();
  };

  const moveFromHandle = (item: NavItem, from: number, to: number) => {
    move(from, to);
    // Moving the row in the list takes the focus off its handle.
    requestAnimationFrame(() =>
      document.getElementById(handleId(item))?.focus()
    );
  };

  const remove = (index: number) => {
    const item = ordered[index];
    // The focus moves on to the next button, as this one goes with its row.
    // After the last one, the toggle goes too, so the empty note takes it.
    const next = ordered[index + 1] ?? ordered[index - 1];

    onRemove(item.id).catch(() =>
      enqueueSnackbar(Messages.removeFailed(item.text ?? ''), {
        variant: 'error',
      })
    );
    setAnnouncement(Messages.removed(item.text ?? ''));

    if (next) {
      requestAnimationFrame(() =>
        document.getElementById(removeId(next))?.focus()
      );
    } else {
      focusEmptyNote.current = true;
    }
  };

  const toggleLabel = editing ? Messages.doneEditing : Messages.edit;

  const toggle = (
    <Tooltip title={toggleLabel} placement="right" arrow>
      <IconButton
        ref={toggleRef}
        size="small"
        color={editing ? 'primary' : 'default'}
        aria-label={toggleLabel}
        onClick={editing ? stopEditing : () => setEditing(true)}
        data-reveal={editing ? undefined : true}
        data-testid="starred-edit-toggle"
      >
        {editing ? (
          <EditOffOutlined fontSize="small" />
        ) : (
          <EditOutlined fontSize="small" />
        )}
      </IconButton>
    </Tooltip>
  );

  return (
    <Box
      component="li"
      // Folded away in the rail, an empty section holds nothing to list.
      role={empty && !drawerOpen ? 'none' : undefined}
      sx={[styles.root, editing && canReorder && styles.reordering]}
      onKeyDown={handleKeyDown}
      data-testid="starred-section"
    >
      {/* Empty, the section folds away with the drawer: in the rail its
          heading would be a second divider. */}
      <Collapse
        in={drawerOpen || !empty}
        timeout={transition.duration}
        easing={transition.easing}
        unmountOnExit
      >
        <List
          ref={listRef}
          disablePadding
          aria-label={HEADING.text}
          onDragStart={(event) => editing && event.preventDefault()}
        >
          <SidebarNavItem
            item={HEADING}
            drawerOpen={drawerOpen}
            trailingControl={!empty && toggle}
          />
          {empty && (
            <Box component="li" sx={styles.empty} data-testid="starred-empty">
              <Paper
                ref={(note: HTMLDivElement | null) => {
                  if (note && focusEmptyNote.current) {
                    focusEmptyNote.current = false;
                    note.focus();
                  }
                }}
                variant="dashed"
                tabIndex={-1}
                sx={styles.emptyNote}
                data-testid="starred-empty-note"
              >
                <StarIcon sx={styles.emptyStar} />
                <Typography
                  variant="caption"
                  color="text.secondary"
                  sx={styles.emptyText}
                >
                  {Messages.empty}
                </Typography>
              </Paper>
            </Box>
          )}
          <DndContext
            sensors={sensors}
            modifiers={[restrictToRows]}
            accessibility={{ announcements }}
            onDragStart={handleDragStart}
            onDragEnd={handleDragEnd}
            onDragCancel={() => setDragRange(null)}
          >
            <SortableContext
              items={ordered.map(({ id }) => id)}
              strategy={verticalListSortingStrategy}
            >
              {ordered.map((item, index) => (
                <SortableNavItem
                  key={item.id}
                  sortable={editing && canReorder}
                  item={item}
                  activeItem={activeItem}
                  drawerOpen={drawerOpen}
                  onClick={onItemClick}
                  disableLink={editing}
                  renderControls={(handleRef) =>
                    editing && (
                      <Box sx={styles.rowControls}>
                        {canReorder && (
                          <ReorderHandle
                            ref={handleRef}
                            id={handleId(item)}
                            text={item.text ?? ''}
                            index={index}
                            count={ordered.length}
                            describedBy={INSTRUCTIONS_ID}
                            onMove={(to) => moveFromHandle(item, index, to)}
                            testId={`navitem-${item.id}-handle`}
                          />
                        )}
                        <Tooltip
                          title={Messages.removeTooltip}
                          placement="right"
                          arrow
                        >
                          <IconButton
                            id={removeId(item)}
                            size="small"
                            color="secondary"
                            aria-label={Messages.remove(item.text ?? '')}
                            onClick={() => remove(index)}
                            data-testid={`navitem-${item.id}-remove`}
                          >
                            <DeleteOutlineOutlined fontSize="small" />
                          </IconButton>
                        </Tooltip>
                      </Box>
                    )
                  }
                />
              ))}
            </SortableContext>
          </DndContext>
        </List>
      </Collapse>
      <Box id={INSTRUCTIONS_ID} sx={visuallyHidden}>
        {Messages.reorderHelp}
      </Box>
      <Box aria-live="polite" sx={visuallyHidden}>
        {announcement}
      </Box>
    </Box>
  );
};

export default StarredSection;
