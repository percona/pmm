import { NavItem } from 'types/navigation.types';

export interface NavigationContextProps {
  navTree: NavItem[];
  // The signed-in user's starred dashboards, once loaded.
  starred?: NavItem[];
  navOpen: boolean;
  setNavOpen: (open: boolean) => void;
}
