import { listItemTextClasses } from '@mui/material/ListItemText';
import { Theme } from '@mui/material/styles';
import { appearOnOpenMixin, drawerTransition } from '../drawer/Drawer.styles';

// The rail row's height: NavItem's 24px icon line.
const RAIL_LABEL_HEIGHT = 24;

export const getStyles = (theme: Theme, drawerOpen: boolean, level: number) => {
  const drawerTiming = drawerTransition(theme, drawerOpen);
  const sectionPaddingTop = 3;
  const sectionPaddingBottom = 1;
  // Gap between an expanded item's end and the edge of its list, at every
  // level; the group chevron and item actions sit at that same inset.
  const itemEnd = 0.5;
  const radius = theme.shape.borderRadiusXl;

  const trailingButtonPlace = {
    position: 'absolute',
    top: '50%',
    right: theme.spacing(itemEnd),
    transform: 'translateY(-50%)',
  } as const;

  return {
    // The label keeps its line and is clipped by the item rather than
    // squeezed, fading out as the drawer narrows.
    navItem: {
      overflow: 'hidden',
      transition: [
        theme.transitions.create(
          ['padding', 'margin', 'border-radius'],
          drawerTiming
        ),
        theme.transitions.create('background-color', {
          duration: theme.transitions.duration.shortest,
        }),
      ].join(', '),

      [`.${listItemTextClasses.root}`]: {
        opacity: drawerOpen ? 1 : 0,
        transition: theme.transitions.create('opacity', drawerTiming),
      },

      // A two-line label eases down to the rail's 24px icon row and back, in
      // step with the drawer, instead of changing the item's height at once.
      [`.${listItemTextClasses.primary}`]: {
        maxHeight: drawerOpen ? '2lh' : RAIL_LABEL_HEIGHT,
        transition: theme.transitions.create('max-height', drawerTiming),
      },

      // NavItem holds its badge on the first line of a wrapped label; centred,
      // it stays level with the chevron or action beside it.
      [`& > .${listItemTextClasses.root} + *`]: {
        alignSelf: 'center',
      },
    },
    itemEnd: drawerOpen ? { mr: itemEnd } : {},
    // Open, top-level items run flush left and round off on the right;
    // collapsed, they are square rows that centre the 24px icon.
    navItemRoot: drawerOpen
      ? { borderRadius: `0 ${radius}px ${radius}px 0` }
      : { borderRadius: 0, px: 1.5 },
    // Keeps the label clear of a button laid over the item's end: a group's
    // chevron or an item's action.
    navItemWithButton: drawerOpen ? { pr: 5.5 } : {},
    // Optically aligns a child's icon with its siblings' labels: the padding
    // matches NavItem's 8px icon-to-label gap.
    childIcon: drawerOpen ? { pl: 1 } : {},
    groupRow: {
      position: 'relative',
      overflow: 'hidden',
    },
    itemAction: {
      ...trailingButtonPlace,
      ...appearOnOpenMixin(theme),
    },
    // Fades out at once on collapse and in once the drawer has widened, so it
    // never passes over the icon. Open, it inherits rather than forcing visible,
    // so a toggle inside a closed group stays hidden and out of the tab order.
    groupToggle: {
      ...trailingButtonPlace,
      opacity: drawerOpen ? 1 : 0,
      visibility: drawerOpen ? 'inherit' : 'hidden',
      transition: [
        theme.transitions.create(['opacity', 'visibility'], {
          duration: theme.transitions.duration.shorter,
          delay: drawerOpen ? drawerTiming.duration / 2 : 0,
        }),
        theme.transitions.create('background-color', {
          duration: theme.transitions.duration.shortest,
        }),
      ].join(', '),
    },
    listCollapsible:
      level === 0
        ? {
            pl: 4.75,
            pb: 2,
          }
        : level === 1
          ? {
              ml: 3.5,
              pl: 1,
              borderLeft: 1,
              borderColor: theme.palette.divider,
            }
          : {},
    listItemButton: {
      px: 2,
    },
    // Collapsed, the row closes to a divider with 8px either side.
    sectionRow: {
      overflowX: 'clip',
      pl: 2,
      pr: 1,
      pt: drawerOpen ? sectionPaddingTop : 1,
      pb: sectionPaddingBottom,
      minHeight: 17,
      gap: 0.5,
      transition: theme.transitions.create('padding', drawerTiming),
    },
    // Animating grid rows between 1fr and 0fr eases the label's height to and
    // from nothing, which a height of auto can't do.
    sectionLabel: {
      display: 'grid',
      gridTemplateRows: drawerOpen ? '1fr' : '0fr',
      minWidth: 0,
      opacity: drawerOpen ? 1 : 0,
      transition: theme.transitions.create(
        ['grid-template-rows', 'opacity'],
        drawerTiming
      ),
    },
    sectionLine: {
      position: 'absolute',
      top: theme.spacing(1),
      left: theme.spacing(1),
      right: theme.spacing(1),
      borderTop: 1,
      borderColor: 'divider',
      opacity: drawerOpen ? 0 : 1,
      transition: theme.transitions.create('opacity', drawerTiming),
    },
    // Centred on the label's line rather than the whole row.
    sectionControl: {
      position: 'absolute',
      top: theme.spacing(sectionPaddingTop),
      bottom: theme.spacing(sectionPaddingBottom),
      right: theme.spacing(itemEnd),
      display: 'flex',
      alignItems: 'center',
      ...appearOnOpenMixin(theme),
    },
    // Takes the row's cursor, such as grab while a list is reordered.
    disabledLink: {
      cursor: 'inherit',
    },
    sectionHeading: {
      m: 0,
      minHeight: 0,
      overflow: 'hidden',

      [`.${listItemTextClasses.primary}`]: {
        ...theme.typography.overline,
        fontSize: theme.typography.pxToRem(11),
        letterSpacing: '0.125em',
        color: theme.palette.text.secondary,
        whiteSpace: 'nowrap',
      },
    },
    // Already there when the panel opens, 8px in from its edge like a menu
    // row's action.
    flyoutAction: {
      ...trailingButtonPlace,
      right: theme.spacing(1),
    },
    textOnly: {
      m: 0,
      pl: 3,

      [`.${listItemTextClasses.primary}`]: {
        fontSize: 12,
        fontWeight: 500,
        color: theme.palette.text.secondary,
        fontFamily: theme.typography.body1.fontFamily,
      },

      [`.${listItemTextClasses.secondary}`]: {
        fontSize: 14,
        fontWeight: 475,
        color: theme.palette.text.secondary,
        fontFamily: 'Roboto Mono, monospace',
      },
    },
  };
};
