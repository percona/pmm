import { NAV_SECTIONS } from 'contexts/navigation/navigation.constants';

const SECTION = NAV_SECTIONS.starred.text;

export const Messages = {
  edit: 'Edit starred dashboards',
  doneEditing: 'Done editing',
  removeTooltip: `Remove from ${SECTION}`,
  remove: (name: string) => `Remove ${name} from ${SECTION}`,
  reorderHelp:
    'Drag to move, or use the arrow keys. Press Enter for more options.',
  moved: (name: string, position: number, count: number) =>
    `${name} moved to position ${position} of ${count}.`,
  removed: (name: string) => `${name} removed from ${SECTION}.`,
  removeFailed: (name: string) => `Failed to remove ${name} from ${SECTION}`,
  empty: 'Click the star on a dashboard to add it here.',
};
