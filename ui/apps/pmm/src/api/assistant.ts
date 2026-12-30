import type {
  AssistantConnectionTest,
  AssistantSettings,
  ChangeAssistantSettingsPayload,
  Conversation,
  ConversationMessage,
  CreateInvestigationPayload,
  Investigation,
  InvestigationsPage,
  Pin,
  SavedConversation,
  SavedInvestigation,
  SearchConversationsParams,
  SearchInvestigationsParams,
  UpdateInvestigationPayload,
} from 'types/assistant.types';
import { api } from './api';

interface AssistantSettingsResponse {
  settings: AssistantSettings;
}

export const getAssistantSettings = async () => {
  const res = await api.get<AssistantSettingsResponse>('/assistant/settings');
  return res.data.settings;
};

export const changeAssistantSettings = async (
  payload: ChangeAssistantSettingsPayload
) => {
  const res = await api.put<AssistantSettingsResponse>(
    '/assistant/settings',
    payload
  );
  return res.data.settings;
};

export const testAssistantConnection = async () => {
  const res = await api.post<AssistantConnectionTest>(
    '/assistant/settings:test',
    {}
  );
  return res.data;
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
  ...changes
}: UpdateInvestigationPayload) => {
  const res = await api.put<{ investigation: Investigation }>(
    `${INVESTIGATIONS_URL}/${investigationId}`,
    changes
  );
  return res.data.investigation;
};

export const deleteInvestigation = async (investigationId: string) => {
  await api.delete(`${INVESTIGATIONS_URL}/${investigationId}`);
};
