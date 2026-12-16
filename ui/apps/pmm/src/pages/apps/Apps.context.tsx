import {
  createContext,
  type FC,
  type PropsWithChildren,
  useCallback,
  useContext,
  useMemo,
  useState,
} from 'react';
import { APPS, type AppState, type CatalogApp } from './Apps.data';

interface AppsCatalog {
  apps: CatalogApp[];
  find: (slug?: string) => CatalogApp | undefined;
  setState: (slug: string, state: AppState) => void;
  applyUpdate: (slug: string) => void;
}

const AppsCatalogContext = createContext<AppsCatalog | undefined>(undefined);

// Prototype store: changes live in memory and reset on reload.
export const AppsCatalogProvider: FC<PropsWithChildren> = ({ children }) => {
  const [apps, setApps] = useState(APPS);

  const find = useCallback(
    (slug?: string) => apps.find((app) => app.slug === slug),
    [apps]
  );

  const setState = useCallback((slug: string, state: AppState) => {
    setApps((current) =>
      current.map((app) =>
        app.slug === slug
          ? {
              ...app,
              state,
              enabledAt:
                state === 'enabled'
                  ? new Date().toISOString().slice(0, 10)
                  : app.enabledAt,
              runs: app.runs ?? 0,
            }
          : app
      )
    );
  }, []);

  const applyUpdate = useCallback((slug: string) => {
    setApps((current) =>
      current.map((app) =>
        app.slug === slug && app.update
          ? { ...app, version: app.update, update: undefined }
          : app
      )
    );
  }, []);

  const value = useMemo(
    () => ({ apps, find, setState, applyUpdate }),
    [apps, find, setState, applyUpdate]
  );

  return (
    <AppsCatalogContext.Provider value={value}>
      {children}
    </AppsCatalogContext.Provider>
  );
};

export const useAppsCatalog = () => {
  const context = useContext(AppsCatalogContext);

  if (!context) {
    throw new Error('useAppsCatalog must be used inside AppsCatalogProvider');
  }

  return context;
};
