import { useSettings } from 'contexts/settings';
import { useUser } from 'contexts/user';
import { explorePath, type ExploreTarget } from '../uiState';

// A page of PMM with the same data as a block or a step.
export type PmmPage = { label: string } & (
  | { path: string }
  | { explore: Omit<ExploreTarget, 'datasourceUid'> }
);

// The page's router path, or null when the user can't open it.
export const usePmmPagePath = (page?: PmmPage): string | null => {
  const { user } = useUser();
  const { settings } = useSettings();

  if (!page || 'path' in page) {
    return page?.path ?? null;
  }
  const datasourceUid = settings?.frontend.datasources?.Metrics?.uid;
  // The same condition as the Explore item of the navigation.
  if (!settings?.frontend.exploreEnabled || !user?.isEditor || !datasourceUid) {
    return null;
  }
  return explorePath({ datasourceUid, ...page.explore });
};
