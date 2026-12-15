import { NavItem } from 'types/navigation.types';

export interface NavigationContextProps {
  navTree: NavItem[];
  // The signed-in user's starred dashboards, once loaded.
  starred?: NavItem[];
  // Saves the order of the starred entries, given by their ids.
  reorderStarred: (ids: string[]) => void;
  // Unstars the dashboard behind a starred entry.
  removeStarred: (id: string) => Promise<void>;
  navOpen: boolean;
  setNavOpen: (open: boolean) => void;
}
