import Box from '@mui/material/Box';
import Collapse from '@mui/material/Collapse';
import List from '@mui/material/List';
import Paper from '@mui/material/Paper';
import Typography from '@mui/material/Typography';
import { useTheme } from '@mui/material/styles';
import { StarIcon } from '@percona/peak-ui';
import { NAV_SECTIONS } from 'contexts/navigation/navigation.constants';
import type { FC } from 'react';
import type { NavItem } from 'types/navigation.types';
import { drawerTransition } from '../drawer/Drawer.styles';
import SidebarNavItem from '../nav-item/SidebarNavItem';
import { styles } from './StarredSection.styles';

const HEADING = NAV_SECTIONS.starred;

interface Props {
  items: NavItem[];
  activeItem?: NavItem;
  drawerOpen: boolean;
  onItemClick?: () => void;
}

// The dashboards the user starred in Grafana.
const StarredSection: FC<Props> = ({
  items,
  activeItem,
  drawerOpen,
  onItemClick,
}) => {
  const theme = useTheme();
  const empty = !items.length;
  const transition = drawerTransition(theme, drawerOpen);

  return (
    <Box
      component="li"
      // Folded away in the rail, an empty section holds nothing to list.
      role={empty && !drawerOpen ? 'none' : undefined}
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
        <List disablePadding aria-label={HEADING.text}>
          <SidebarNavItem item={HEADING} drawerOpen={drawerOpen} />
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
          {items.map((item) => (
            <SidebarNavItem
              key={item.id}
              item={item}
              activeItem={activeItem}
              drawerOpen={drawerOpen}
              onClick={onItemClick}
            />
          ))}
        </List>
      </Collapse>
    </Box>
  );
};

export default StarredSection;
