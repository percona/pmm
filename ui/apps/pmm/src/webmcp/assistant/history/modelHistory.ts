import type { ChatMessage } from '@mui/x-chat/headless';
import type { ApiMessage } from '../chatCompletionsAdapter';
import type { AnswerUsage } from '../usage/answerUsage';

export const LEFT_OUT = '[result left out to save space]';
// The last exchanges that the model gets with all their tool results.
const WHOLE_EXCHANGES = 2;
// A shorter result is worth its space.
const MAX_OLD_RESULT = 200;

// What the chat keeps with a question, besides what it shows.
export interface QuestionData {
  asPage?: boolean;
  // The Grafana alert rules whose alerts it is about.
  alertRuleUids?: string[];
}

// What the adapter keeps with an answer, besides what the chat shows.
export interface AnswerData {
  // The chat's ID of the message it answers.
  questionId?: string;
  // The question, the answer and the tool calls between them; missing for an answer that did not finish.
  apiMessages?: ApiMessage[];
  // Missing when the provider sent none.
  usage?: AnswerUsage;
}

export const questionData = ({ metadata }: ChatMessage) =>
  (metadata ?? {}) as QuestionData;

export const answerData = ({ metadata }: ChatMessage) =>
  (metadata ?? {}) as AnswerData;

export const textOf = ({ parts }: ChatMessage) =>
  parts.flatMap((part) => (part.type === 'text' ? [part.text] : [])).join('\n');

const shorten = (message: ApiMessage): ApiMessage =>
  message.role === 'tool' && message.content.length > MAX_OLD_RESULT
    ? { ...message, content: LEFT_OUT }
    : message;

// The finished exchanges of a chat for the model. Every tool call keeps its result message, as providers require.
export const toModelHistory = (messages: ChatMessage[]): ApiMessage[] => {
  const exchanges = messages
    .map((message) => answerData(message).apiMessages ?? [])
    .filter(({ length }) => length > 0);
  return exchanges.flatMap((exchange, i) =>
    i < exchanges.length - WHOLE_EXCHANGES ? exchange.map(shorten) : exchange
  );
};
