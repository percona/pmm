export type ReasoningEffort = '' | 'low' | 'medium' | 'high';

// Callers who are not PMM administrators only get enabled and model.
export interface AssistantSettings {
  enabled: boolean;
  baseUrl: string;
  model: string;
  reasoningEffort: ReasoningEffort;
  apiKeySet: boolean;
}

// An API key left out keeps the stored one, and an empty one removes it.
export type ChangeAssistantSettingsPayload = Partial<
  Omit<AssistantSettings, 'apiKeySet'>
> & { apiKey?: string };

export interface AssistantConnectionTest {
  ok: boolean;
  reason: string;
}

export interface Conversation {
  conversationId: string;
  title: string;
  // RFC 3339.
  createdAt: string;
  updatedAt: string;
}

export interface ConversationMessage {
  role: 'user' | 'assistant';
  // A UUID made by this client, the same for a question and its answer.
  exchangeId: string;
  // What the chat shows, and what the model said and read, as JSON arrays: keys inside a string keep their case.
  parts: string;
  apiMessages: string;
  // Set by PMM Server, in RFC 3339.
  createdAt?: string;
}

export interface SavedConversation {
  conversation: Conversation;
  messages: ConversationMessage[];
}

export interface SearchConversationsParams {
  // In the titles and in what the user asked.
  search?: string;
  pageSize?: number;
}

// A block that the user keeps on the assistant's page.
export interface Pin {
  pinId: string;
  title: string;
  // The input of pmm_ui_show_block as a JSON object, without data.
  block: string;
  createdAt: string;
}

export type InvestigationStatus = 'open' | 'resolved';

export interface Investigation {
  investigationId: string;
  title: string;
  status: InvestigationStatus;
  // Markdown.
  summary: string;
  rootCause: string;
  fix: string;
  serviceNames: string[];
  // The login of the user who saved it.
  author: string;
  isAuthor: boolean;
  shared: boolean;
  // False without a saved chat, and when the chat holds data that the author read with other permissions.
  shareable: boolean;
  // For the author, and for PMM administrators once it is shared.
  canDelete: boolean;
  // Whether its texts began as a draft of the model.
  drafted: boolean;
  // Empty when the chat was deleted, and for everybody but the author.
  conversationId: string;
  // RFC 3339.
  createdAt: string;
  updatedAt: string;
}

export interface SavedInvestigation {
  investigation: Investigation;
  // A JSON array: keys inside a string keep their case.
  evidence: string;
}

export type CreateInvestigationPayload = Omit<
  Investigation,
  | 'investigationId'
  | 'author'
  | 'isAuthor'
  | 'shareable'
  | 'canDelete'
  | 'createdAt'
  | 'updatedAt'
> & { evidence: string };

export type UpdateInvestigationPayload = Pick<
  Investigation,
  'investigationId'
> &
  Partial<
    Pick<
      Investigation,
      'title' | 'status' | 'summary' | 'rootCause' | 'fix' | 'shared'
    >
  >;

export interface SearchInvestigationsParams {
  // In the titles, the texts and the service names.
  search?: string;
  // The user's own, or those of others; both without it.
  scope?: 'mine' | 'shared';
  status?: InvestigationStatus;
  serviceName?: string;
  pageIndex?: number;
  pageSize?: number;
}

export interface InvestigationsPage {
  investigations: Investigation[];
  totalItems: number;
}
