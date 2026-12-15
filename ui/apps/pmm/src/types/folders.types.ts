export interface DashboardFolder {
  id: number;
  uid: string;
  title: string;
}
export type GetFoldersResponse = DashboardFolder[];

export interface FolderSearchHit {
  id: number;
  uid: string;
  title: string;
  folderUid?: string;
  folderTitle?: string;
}

export interface CreateFolderPayload {
  title: string;
}
