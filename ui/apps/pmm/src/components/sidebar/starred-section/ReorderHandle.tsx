import DragIndicator from '@mui/icons-material/DragIndicator';
import IconButton from '@mui/material/IconButton';
import Menu from '@mui/material/Menu';
import MenuItem from '@mui/material/MenuItem';
import { Tooltip } from '@percona/peak-ui';
import { type FC, type Ref, useState } from 'react';
import { Messages } from './ReorderHandle.messages';

interface Props {
  ref?: Ref<HTMLButtonElement>;
  id: string;
  text: string;
  index: number;
  count: number;
  describedBy: string;
  onMove: (to: number) => void;
  testId: string;
}

// Space picks the entry up for dnd-kit's keyboard moves. A click or Enter
// opens Move up and Move down, to reorder without dragging.
const ReorderHandle: FC<Props> = ({
  ref,
  id,
  text,
  index,
  count,
  describedBy,
  onMove,
  testId,
}) => {
  const [menuAnchor, setMenuAnchor] = useState<HTMLElement | null>(null);
  const [tooltipOpen, setTooltipOpen] = useState(false);
  const menuId = `${id}-menu`;

  const move = (to: number) => {
    setMenuAnchor(null);
    onMove(to);
  };

  return (
    <>
      {/* Shut once the handle is pressed or Space picks its entry up, so it
          never stays behind a dragged row, and while its menu is open. */}
      <Tooltip
        title={Messages.tooltip}
        placement="right"
        arrow
        open={tooltipOpen && !menuAnchor}
        onOpen={() => setTooltipOpen(true)}
        onClose={() => setTooltipOpen(false)}
      >
        <IconButton
          ref={ref}
          id={id}
          size="small"
          color="secondary"
          aria-label={Messages.reorder(text)}
          aria-describedby={describedBy}
          aria-haspopup="menu"
          aria-expanded={!!menuAnchor}
          aria-controls={menuAnchor ? menuId : undefined}
          onClick={(event) => setMenuAnchor(event.currentTarget)}
          // A button clicks when Space comes back up, which would open the
          // menu as the entry is picked up or dropped.
          onKeyUp={(event) => event.key === ' ' && event.preventDefault()}
          onPointerDown={() => setTooltipOpen(false)}
          onKeyDown={(event) => event.key === ' ' && setTooltipOpen(false)}
          data-testid={testId}
          sx={{ cursor: 'grab' }}
        >
          <DragIndicator fontSize="small" />
        </IconButton>
      </Tooltip>
      <Menu
        id={menuId}
        anchorEl={menuAnchor}
        open={!!menuAnchor}
        onClose={() => setMenuAnchor(null)}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
        transformOrigin={{ vertical: 'top', horizontal: 'right' }}
      >
        <MenuItem disabled={index === 0} onClick={() => move(index - 1)}>
          {Messages.moveUp}
        </MenuItem>
        <MenuItem
          disabled={index === count - 1}
          onClick={() => move(index + 1)}
        >
          {Messages.moveDown}
        </MenuItem>
      </Menu>
    </>
  );
};

export default ReorderHandle;
