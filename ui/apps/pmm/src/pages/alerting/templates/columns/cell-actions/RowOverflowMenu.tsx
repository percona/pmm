import { useState, type FC, type ReactNode } from 'react';
import IconButton from '@mui/material/IconButton';
import Menu from '@mui/material/Menu';
import Tooltip from '@mui/material/Tooltip';
import MoreVertIcon from '@mui/icons-material/MoreVert';

interface Props {
  // What the menu is for, for the tooltip and a screen reader.
  label: string;
  'data-testid'?: string;
  // Menu items; each gets `close` to call when it is chosen.
  children: (close: () => void) => ReactNode;
}

// A row's secondary actions, behind one ⋮ button.
export const RowOverflowMenu: FC<Props> = ({
  label,
  'data-testid': testId,
  children,
}) => {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const close = () => setAnchor(null);

  return (
    <>
      <Tooltip title={label} arrow>
        <IconButton
          size="small"
          aria-label={label}
          aria-haspopup="true"
          aria-expanded={anchor ? 'true' : undefined}
          data-testid={testId}
          onClick={(event) => setAnchor(event.currentTarget)}
        >
          <MoreVertIcon fontSize="small" />
        </IconButton>
      </Tooltip>
      <Menu anchorEl={anchor} open={anchor !== null} onClose={close}>
        {children(close)}
      </Menu>
    </>
  );
};

export default RowOverflowMenu;
