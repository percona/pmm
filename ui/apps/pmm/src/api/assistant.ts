import type {
  AssistantConnectionTest,
  AssistantPage,
  AssistantSettings,
  AssistantUsage,
  ChangeAssistantSettingsPayload,
  Conversation,
  ConversationMessage,
  CreateInvestigationPayload,
  CreatePagePayload,
  Investigation,
  InvestigationsPage,
  MyUsage,
  PageShare,
  Pin,
  SavedConversation,
  SavedInvestigation,
  SearchConversationsParams,
  SearchInvestigationsParams,
  TokenUsage,
  UpdateInvestigationPayload,
  UpdatePagePayload,
  UsagePeriod,
} from 'types/assistant.types';
import { api } from './api';

// An int64 comes as a string.
type Int64Strings<T, K extends keyof T> = Omit<T, K> & Record<K, string>;

interface AssistantSettingsResponse {
  settings: Int64Strings<AssistantSettings, 'dailyTokenLimit'>;
}

const toSettings = ({
  settings,
}: AssistantSettingsResponse): AssistantSettings => ({
  ...settings,
  dailyTokenLimit: Number(settings.dailyTokenLimit),
});

export const getAssistantSettings = async () => {
  const res = await api.get<AssistantSettingsResponse>('/assistant/settings');
  return toSettings(res.data);
};

export const changeAssistantSettings = async (
  payload: ChangeAssistantSettingsPayload
) => {
  const res = await api.put<AssistantSettingsResponse>(
    '/assistant/settings',
    payload
  );
  return toSettings(res.data);
};

export const testAssistantConnection = async () => {
  const res = await api.post<AssistantConnectionTest>(
    '/assistant/settings:test',
    {}
  );
  return res.data;
};

const USAGE_URL = '/assistant/usage';

type TokenUsageResponse = Int64Strings<
  TokenUsage,
  Exclude<keyof TokenUsage, 'cost'>
>;

const toTokenUsage = ({ cost, ...counts }: TokenUsageResponse): TokenUsage => ({
  requests: Number(counts.requests),
  requestsWithoutCost: Number(counts.requestsWithoutCost),
  inputTokens: Number(counts.inputTokens),
  cachedTokens: Number(counts.cachedTokens),
  outputTokens: Number(counts.outputTokens),
  cost,
});

const withTokenUsage = <T extends { usage: TokenUsageResponse }>({
  usage,
  ...item
}: T) => ({ ...item, usage: toTokenUsage(usage) });

// What the user took on the present UTC day.
export const getMyUsage = async (signal: AbortSignal): Promise<MyUsage> => {
  const { data } = await api.get<
    Int64Strings<MyUsage, 'tokensToday' | 'dailyTokenLimit'>
  >(`${USAGE_URL}/me`, { signal, disableNotifications: true });
  return {
    ...data,
    tokensToday: Number(data.tokensToday),
    dailyTokenLimit: Number(data.dailyTokenLimit),
  };
};

// What all users took. Only for PMM administrators.
export const getUsage = async (
  params: UsagePeriod,
  signal: AbortSignal
): Promise<AssistantUsage> => {
  const { data } = await api.get<{
    total: TokenUsageResponse;
    byUser: { userId: number; login: string; usage: TokenUsageResponse }[];
    byModel: { model: string; usage: TokenUsageResponse }[];
    byDay: { day: string; usage: TokenUsageResponse }[];
  }>(USAGE_URL, { params, signal, disableNotifications: true });
  return {
    total: toTokenUsage(data.total),
    byUser: data.byUser.map(withTokenUsage),
    byModel: data.byModel.map(withTokenUsage),
    byDay: data.byDay.map(withTokenUsage),
  };
};

const CONVERSATIONS_URL = '/assistant/conversations';

// A POST, because URLs end up in access logs.
export const searchConversations = async (
  params: SearchConversationsParams,
  signal: AbortSignal
) => {
  const res = await api.post<{ conversations: Conversation[] }>(
    `${CONVERSATIONS_URL}:search`,
    params,
    { signal, disableNotifications: true }
  );
  return res.data.conversations;
};

export const getConversation = async (
  conversationId: string,
  signal: AbortSignal
) => {
  const res = await api.get<SavedConversation>(
    `${CONVERSATIONS_URL}/${conversationId}`,
    { signal, disableNotifications: true }
  );
  return res.data;
};

// The ID is a UUID made by this client: a request that is repeated with it creates one conversation.
export const createConversation = async (
  payload: Pick<Conversation, 'conversationId' | 'title'> & {
    messages: ConversationMessage[];
  },
  signal: AbortSignal
) => {
  await api.post(CONVERSATIONS_URL, payload, {
    signal,
    disableNotifications: true,
  });
};

// Messages sent again to the same position with the same exchange ID are saved once.
export const appendMessages = async (
  conversationId: string,
  payload: { position: number; messages: ConversationMessage[] },
  signal: AbortSignal
) => {
  await api.post(`${CONVERSATIONS_URL}/${conversationId}/messages`, payload, {
    signal,
    disableNotifications: true,
  });
};

export const renameConversation = async ({
  conversationId,
  title,
}: Pick<Conversation, 'conversationId' | 'title'>) => {
  await api.put(`${CONVERSATIONS_URL}/${conversationId}`, { title });
};

export const deleteConversation = async (conversationId: string) => {
  await api.delete(`${CONVERSATIONS_URL}/${conversationId}`);
};

export const deleteAllConversations = async () => {
  await api.delete(CONVERSATIONS_URL);
};

const PINS_URL = '/assistant/pins';

export const listPins = async (signal: AbortSignal) => {
  const res = await api.get<{ pins: Pin[] }>(PINS_URL, {
    signal,
    disableNotifications: true,
  });
  return res.data.pins;
};

export const createPin = async (payload: Pick<Pin, 'title' | 'block'>) => {
  await api.post(PINS_URL, payload);
};

export const pinPage = async (pageId: string) => {
  await api.post(PINS_URL, { pageId });
};

export const renamePin = async ({
  pinId,
  title,
}: Pick<Pin, 'pinId' | 'title'>) => {
  await api.put(`${PINS_URL}/${pinId}`, { title });
};

// Takes the IDs of all pins, in their new order.
export const reorderPins = async (pinIds: string[]) => {
  await api.post(`${PINS_URL}:reorder`, { pinIds });
};

export const deletePin = async (pinId: string) => {
  await api.delete(`${PINS_URL}/${pinId}`);
};

const INVESTIGATIONS_URL = '/assistant/investigations';

// A POST, because URLs end up in access logs.
export const searchInvestigations = async (
  params: SearchInvestigationsParams,
  signal: AbortSignal
) => {
  const res = await api.post<InvestigationsPage>(
    `${INVESTIGATIONS_URL}:search`,
    params,
    { signal, disableNotifications: true }
  );
  return res.data;
};

export const getInvestigation = async (
  investigationId: string,
  signal: AbortSignal
) => {
  const res = await api.get<SavedInvestigation>(
    `${INVESTIGATIONS_URL}/${encodeURIComponent(investigationId)}`,
    { signal, disableNotifications: true }
  );
  return res.data;
};

// Up to 3 that the user can read, the most similar first.
export const listSimilarInvestigations = async (
  investigationId: string,
  signal: AbortSignal
) => {
  const res = await api.get<Pick<InvestigationsPage, 'investigations'>>(
    `${INVESTIGATIONS_URL}/${encodeURIComponent(investigationId)}/similar`,
    { signal, disableNotifications: true }
  );
  return res.data.investigations;
};

export const createInvestigation = async (
  payload: CreateInvestigationPayload
) => {
  const res = await api.post<{ investigation: Investigation }>(
    INVESTIGATIONS_URL,
    payload
  );
  return res.data.investigation;
};

export const updateInvestigation = async ({
  investigationId,
  timeline,
  ...changes
}: UpdateInvestigationPayload) => {
  const res = await api.put<{ investigation: Investigation }>(
    `${INVESTIGATIONS_URL}/${investigationId}`,
    // In a message of its own, so that no timeline differs from an empty one.
    { ...changes, ...(timeline && { timeline: { events: timeline } }) }
  );
  return res.data.investigation;
};

export const deleteInvestigation = async (investigationId: string) => {
  await api.delete(`${INVESTIGATIONS_URL}/${investigationId}`);
};

const PAGES_URL = '/assistant/pages';

// The user's pages without their content, the last changed first.
export const listPages = async (signal: AbortSignal) => {
  const res = await api.get<{ pages: AssistantPage[] }>(PAGES_URL, {
    signal,
    disableNotifications: true,
  });
  return res.data.pages;
};

export const getPage = async (pageId: string, signal?: AbortSignal) => {
  const res = await api.get<{ page: AssistantPage }>(`${PAGES_URL}/${pageId}`, {
    signal,
    disableNotifications: true,
  });
  return res.data.page;
};

export const createPage = async (payload: CreatePagePayload) => {
  const res = await api.post<{ page: AssistantPage }>(PAGES_URL, payload, {
    disableNotifications: true,
  });
  return res.data.page;
};

export const updatePage = async ({ pageId, ...payload }: UpdatePagePayload) => {
  const res = await api.put<{ page: AssistantPage }>(
    `${PAGES_URL}/${pageId}`,
    payload,
    { disableNotifications: true }
  );
  return res.data.page;
};

// Also deletes its pin and its links.
export const deletePage = async (pageId: string) => {
  await api.delete(`${PAGES_URL}/${pageId}`);
};

const SHARES_URL = '/assistant/shares';

// The links of one of the user's pages, the newest first.
export const listShares = async (pageId: string, signal: AbortSignal) => {
  const res = await api.get<{ shares: PageShare[] }>(
    `${PAGES_URL}/${pageId}/shares`,
    { signal, disableNotifications: true }
  );
  return res.data.shares;
};

export const createShare = async ({
  pageId,
  revision,
}: Pick<AssistantPage, 'pageId' | 'revision'>) => {
  const res = await api.post<{ share: PageShare }>(
    `${PAGES_URL}/${pageId}/shares`,
    { revision }
  );
  return res.data.share;
};

export const getShare = async (shareId: string, signal: AbortSignal) => {
  const res = await api.get<{ share: PageShare }>(`${SHARES_URL}/${shareId}`, {
    signal,
    disableNotifications: true,
  });
  return res.data.share;
};

export const deleteShare = async (shareId: string) => {
  await api.delete(`${SHARES_URL}/${shareId}`);
};
