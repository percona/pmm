import OpenInNew from '@mui/icons-material/OpenInNew';
import IconButton from '@mui/material/IconButton';
import Link, { type LinkProps } from '@mui/material/Link';
import Tooltip from '@mui/material/Tooltip';
import type { FC, MouseEvent } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import { useOpenPath } from '../../useOpenPath';

// The props that open a router path in this tab, and leave a click for a new tab or window to the browser.
export const usePathLinkProps = (path: string) => {
  const openPath = useOpenPath();
  return {
    component: RouterLink,
    to: path,
    onClick: (event: MouseEvent) => {
      if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
        return;
      }
      event.preventDefault();
      openPath(path);
    },
  };
};

interface PathLinkProps extends Pick<
  LinkProps,
  'children' | 'tabIndex' | 'variant'
> {
  path: string;
}

export const PathLink: FC<PathLinkProps> = ({ path, ...props }) => (
  <Link {...usePathLinkProps(path)} {...props} />
);

export const PathButton: FC<{
  label: string;
  path: string;
  tabIndex?: number;
}> = ({ label, path, tabIndex }) => (
  <Tooltip title={label}>
    <IconButton
      size="small"
      aria-label={label}
      tabIndex={tabIndex}
      {...usePathLinkProps(path)}
    >
      <OpenInNew fontSize="inherit" />
    </IconButton>
  </Tooltip>
);
