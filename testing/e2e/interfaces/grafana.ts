export interface GrafanaDatasource {
  id: number;
  name: string;
  type: string;
  uid: string;
}

export interface GrafanaUser {
  id: number;
  isGrafanaAdmin?: boolean;
  login: string;
  name?: string;
}

export interface GrafanaUserSearchResponse {
  users: GrafanaUser[];
}

export interface GrafanaDashboard {
  uid: string;
  url: string;
}

export interface GrafanaSearchHit {
  tags: string[];
  title: string;
  uid: string;
}

export interface GrafanaQueryFrame {
  data: { values: unknown[][] };
  schema: { fields: { name: string }[] };
}

export interface GrafanaQueryResponse {
  results: Record<string, { error?: string; frames: GrafanaQueryFrame[] }>;
}

export interface GrafanaFolder {
  id: number;
  uid: string;
  title: string;
  managedBy: string;
}
