import type { DashboardFolder, FolderSearchHit } from 'types/folders.types';

export const getFolderPaths = (hits: FolderSearchHit[]): DashboardFolder[] => {
  const byUid = new Map(hits.map((hit) => [hit.uid, hit]));
  const pathOf = (hit: FolderSearchHit): string => {
    if (!hit.folderUid) {
      return hit.title;
    }
    const parent = byUid.get(hit.folderUid);
    // A parent the user can't see isn't listed; its title still names it.
    const parentPath = parent ? pathOf(parent) : hit.folderTitle;
    return parentPath ? `${parentPath} / ${hit.title}` : hit.title;
  };

  return hits
    .map((hit) => ({ id: hit.id, uid: hit.uid, title: pathOf(hit) }))
    .sort((a, b) => a.title.localeCompare(b.title));
};
