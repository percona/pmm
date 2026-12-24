import { createContext } from 'react';
import { NavigationContextProps } from './navigation.context.types';

export const NavigationContext = createContext<NavigationContextProps>({
  navTree: [],
  reorderStarred: () => {},
  removeStarred: () => Promise.resolve(),
  navOpen: false,
  setNavOpen: () => {},
});
