import { NAV_SECTIONS } from 'contexts/navigation/navigation.constants';

const SECTION = NAV_SECTIONS.starred.text;

export const Messages = {
  edit: 'Edit starred dashboards',
  doneEditing: 'Done editing',
  removeTooltip: `Remove from ${SECTION}`,
  remove: (name: string) => `Remove ${name} from ${SECTION}`,
  reorderHelp:
    'Press Space to pick up, the arrow keys to move, Space to drop or Escape to cancel. Press Enter for more options.',
  pickedUp: (name: string, position: number, count: number) =>
    `${name} picked up, position ${position} of ${count}.`,
  moved: (name: string, position: number, count: number) =>
    `${name} moved to position ${position} of ${count}.`,
  dropped: (name: string, position: number, count: number) =>
    `${name} dropped at position ${position} of ${count}.`,
  cancelled: (name: string, position: number, count: number) =>
    `Move cancelled. ${name} is back at position ${position} of ${count}.`,
  removed: (name: string) => `${name} removed from ${SECTION}.`,
  removeFailed: (name: string) => `Failed to remove ${name} from ${SECTION}`,
  empty: 'Click the star on a dashboard to add it here.',
};
