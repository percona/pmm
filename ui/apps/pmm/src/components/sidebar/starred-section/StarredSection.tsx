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
import { StarIcon, Tooltip } from '@percona/peak-ui';
import { NAV_SECTIONS } from 'contexts/navigation/navigation.constants';
import { type FC, type KeyboardEvent, useRef, useState } from 'react';
import type { NavItem } from 'types/navigation.types';
import { visuallyHidden } from 'utils/styles.utils';
import { drawerTransition } from '../drawer/Drawer.styles';
import SidebarNavItem from '../nav-item/SidebarNavItem';
import ReorderHandle from './ReorderHandle';
import { getStyles } from './StarredSection.styles';
import { useSortableDrag } from './useSortableDrag';
import { useStarredOrder } from './useStarredOrder';

const HEADING = NAV_SECTIONS.starred;
const INSTRUCTIONS_ID = `${HEADING.id}-reorder-help`;

const handleId = (item: NavItem) => `${item.id}-reorder`;
const removeId = (item: NavItem) => `${item.id}-remove`;

interface Props {
  items: NavItem[];
  onReorder: (ids: string[]) => void;
  onRemove: (id: string) => void;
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
  const listRef = useRef<HTMLUListElement>(null);
  const toggleRef = useRef<HTMLButtonElement>(null);
  const empty = !items.length;
  const canReorder = items.length > 1;
  const transition = drawerTransition(theme, drawerOpen);

  if (editing && (!drawerOpen || empty)) {
    setEditing(false);
  }

  const move = (from: number, to: number) => {
    reorder(from, to);
    setAnnouncement(
      `${ordered[from].text} moved to position ${to + 1} of ${ordered.length}.`
    );
  };

  const drag = useSortableDrag({
    listRef,
    ids: ordered.map(({ id }) => id),
    enabled: editing && canReorder,
    onMove: move,
  });

  const stopEditing = () => {
    drag.cancel();
    setEditing(false);
    setAnnouncement('');
  };

  const handleKeyDown = (event: KeyboardEvent) => {
    if (!editing || event.key !== 'Escape') {
      return;
    }

    event.stopPropagation();

    if (drag.isDragging()) {
      drag.cancel();
    } else {
      stopEditing();
      // The handle that had focus goes away with editing.
      toggleRef.current?.focus();
    }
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
    const next = ordered[index + 1] ?? ordered[index - 1];

    onRemove(item.id);
    setAnnouncement(`${item.text} removed from ${HEADING.text}.`);

    if (next) {
      requestAnimationFrame(() =>
        document.getElementById(removeId(next))?.focus()
      );
    }
  };

  const toggleLabel = editing ? 'Done editing' : 'Edit starred dashboards';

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
          onPointerDown={drag.onPointerDown}
          onPointerMove={drag.onPointerMove}
          onPointerUp={drag.onPointerUp}
          onPointerCancel={drag.onPointerCancel}
          onDragStart={(event) => editing && event.preventDefault()}
        >
          <SidebarNavItem
            item={HEADING}
            drawerOpen={drawerOpen}
            trailingControl={!empty && toggle}
          />
          {empty && (
            <Box component="li" sx={styles.empty} data-testid="starred-empty">
              <Paper variant="dashed" sx={styles.emptyNote}>
                <StarIcon sx={styles.emptyStar} />
                <Typography
                  variant="caption"
                  color="text.secondary"
                  sx={styles.emptyText}
                >
                  Click the star on a dashboard to add it here.
                </Typography>
              </Paper>
            </Box>
          )}
          {ordered.map((item, index) => (
            <SidebarNavItem
              key={item.id}
              item={item}
              activeItem={activeItem}
              drawerOpen={drawerOpen}
              onClick={onItemClick}
              disableLink={editing}
              trailingControl={
                editing && (
                  <Box sx={styles.rowControls}>
                    {canReorder && (
                      <ReorderHandle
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
                      title={`Remove from ${HEADING.text}`}
                      placement="right"
                      arrow
                    >
                      <IconButton
                        id={removeId(item)}
                        size="small"
                        color="secondary"
                        aria-label={`Remove ${item.text} from ${HEADING.text}`}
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
        </List>
      </Collapse>
      <Box id={INSTRUCTIONS_ID} sx={visuallyHidden}>
        Drag to move, or use the arrow keys. Press Enter for more options.
      </Box>
      <Box aria-live="polite" sx={visuallyHidden}>
        {announcement}
      </Box>
    </Box>
  );
};

export default StarredSection;
