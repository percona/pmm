export type ReasoningEffort = '' | 'low' | 'medium' | 'high';

// Callers who are not PMM administrators don't get the address of the provider, the reasoning effort and whether a key is
// stored.
export interface AssistantSettings {
  enabled: boolean;
  baseUrl: string;
  model: string;
  reasoningEffort: ReasoningEffort;
  apiKeySet: boolean;
  // The address of the form for a new ticket, with the placeholders {title}, {text} and {link}; empty if there is none.
  ticketUrlTemplate: string;
  // Tokens that a user can use on one UTC day; 0 for no limit.
  dailyTokenLimit: number;
  // Whether PMM Server refuses the requests over the limit.
  enforceDailyTokenLimit: boolean;
}

// An API key left out keeps the stored one, and an empty one removes it.
export type ChangeAssistantSettingsPayload = Partial<
  Omit<AssistantSettings, 'apiKeySet'>
> & { apiKey?: string };

// What requests to the model provider took.
export interface TokenUsage {
  // Also those that failed or were stopped.
  requests: number;
  requestsWithoutCost: number;
  // With the cached ones.
  inputTokens: number;
  cachedTokens: number;
  outputTokens: number;
  // In USD, as the provider sent it; missing if it sent none.
  cost?: number;
}

export interface MyUsage {
  // Input and output together, on the present UTC day.
  tokensToday: number;
  // 0 for no limit.
  dailyTokenLimit: number;
  // Whether PMM Server refuses the requests over the limit.
  enforced: boolean;
}

// The first and the last UTC day, both included, such as 2026-12-30.
export interface UsagePeriod {
  from: string;
  to: string;
}

export interface AssistantUsage {
  total: TokenUsage;
  // The most tokens first. All service accounts together have the ID 0 and no login.
  byUser: { userId: number; login: string; usage: TokenUsage }[];
  byModel: { model: string; usage: TokenUsage }[];
  // The oldest first, without the days that have no requests.
  byDay: { day: string; usage: TokenUsage }[];
}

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

// A block or a page that the user keeps on the Home.
export interface Pin {
  pinId: string;
  title: string;
  // The input of pmm_ui_show_block as a JSON object, without data. Empty for the pin of a page.
  block: string;
  // Null for the pin of a block.
  page?: AssistantPage | null;
  createdAt: string;
}

// An answer as a page of blocks that the user can edit.
export interface AssistantPage {
  pageId: string;
  title: string;
  // PageContent as JSON, without data. Empty in a list of pages.
  content: string;
  // Goes up with each change of the title or the content.
  revision: number;
  // The pin that keeps the page on the Home, if any.
  pinId: string;
  // False when PMM can't tell who may read the texts: then the readers of a link never get them.
  textsShareable: boolean;
  // Whether the texts can hold data that the user may not read any more. Only getPage tells.
  beyondAccess?: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface CreatePagePayload {
  title: string;
  content: string;
  // The link that the texts come from: PMM Server compares the permissions of its author with those of the user.
  shareId?: string;
  // The chat that the page comes from, also one that PMM Server doesn't have yet.
  conversationId?: string;
}

export interface UpdatePagePayload {
  pageId: string;
  // The revision that the change is based on; PMM Server refuses an older one.
  revision: number;
  title?: string;
  content?: string;
  conversationId?: string;
}

// A page as it was when its link was made. Its readers load the data with their own permissions.
export interface PageShare {
  shareId: string;
  title: string;
  // Without the texts for a reader who may see less than the author did. Empty in a list of links.
  content: string;
  textsHidden: boolean;
  author: string;
  isAuthor: boolean;
  canDelete: boolean;
  // Also the end of the period that the page shows.
  createdAt: string;
}

export type InvestigationStatus = 'open' | 'resolved';

// How sure the author is of the root cause; empty when that is not known.
export type Confidence = '' | 'low' | 'medium' | 'high';

export interface TimelineEvent {
  // RFC 3339.
  time: string;
  text: string;
}

export interface Investigation {
  investigationId: string;
  title: string;
  status: InvestigationStatus;
  // Markdown.
  summary: string;
  rootCause: string;
  fix: string;
  // What happened during the problem, the oldest first.
  timeline: TimelineEvent[];
  confidence: Confidence;
  // Why the confidence is not higher or lower.
  confidenceReason: string;
  serviceNames: string[];
  // The Grafana alert rules whose alerts it is about.
  alertRuleUids: string[];
  // The name of its ticket in another system, such as INC0010023; empty without a ticket.
  ticketId: string;
  // Empty when it is not known.
  ticketUrl: string;
  // The login of the user who saved it.
  author: string;
  isAuthor: boolean;
  shared: boolean;
  // False without a saved chat, and when the chat holds data that the author read with other permissions.
  shareable: boolean;
  // Whether the texts can hold data that the user may not read any more.
  beyondAccess: boolean;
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
  | 'beyondAccess'
  | 'canDelete'
  | 'ticketId'
  | 'ticketUrl'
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
      | 'title'
      | 'status'
      | 'summary'
      | 'rootCause'
      | 'fix'
      | 'timeline'
      | 'confidence'
      | 'confidenceReason'
      | 'shared'
      | 'ticketId'
      | 'ticketUrl'
    >
  > & {
    // Replaces all of the evidence. It needs fromConversation.
    evidence?: string;
    // Whether the texts or the evidence take in newer answers of the chat. PMM Server then checks again who can read it.
    fromConversation?: boolean;
  };

export interface SearchInvestigationsParams {
  // In the titles, the texts and the service names.
  search?: string;
  // The user's own, or those of others; both without it.
  scope?: 'mine' | 'shared';
  status?: InvestigationStatus;
  serviceName?: string;
  // Only the user's own that were saved from this chat.
  conversationId?: string;
  // Only those about an alert of one of these rules, at most 100.
  alertRuleUids?: string[];
  pageIndex?: number;
  pageSize?: number;
}

export interface InvestigationsPage {
  investigations: Investigation[];
  totalItems: number;
}
