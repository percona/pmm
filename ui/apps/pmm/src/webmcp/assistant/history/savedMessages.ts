import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import type { ConversationMessage } from 'types/assistant.types';
import { z } from 'zod';
import { ALERT_RULE_UID } from '../../uiState';
import { parseSnapshot } from '../blocks/parseSnapshot';
import { SHOW_BLOCK_TOOL } from '../blocks/showBlockTool';
import type { ApiMessage } from '../chatCompletionsAdapter';
import { type AnswerUsage, answerUsageSchema } from '../usage/answerUsage';
import {
  type AnswerData,
  answerData,
  LEFT_OUT,
  type QuestionData,
  questionData,
} from './modelHistory';

// What PMM Server takes for the parts and the API messages of one message.
const MAX_BYTES = 1 << 20;
const MAX_TITLE = 60;

// A chat is named by its first question.
export const titleOf = (question: string) => {
  const characters = Array.from(question.trim().replace(/\s+/g, ' '));
  return characters.length > MAX_TITLE
    ? `${characters
        .slice(0, MAX_TITLE - 1)
        .join('')
        .trimEnd()}…`
    : characters.join('');
};

interface AnswerContent {
  parts: ChatMessagePart[];
  apiMessages: ApiMessage[];
}

const byteLength = (content: AnswerContent) =>
  new TextEncoder().encode(
    JSON.stringify(content.parts) + JSON.stringify(content.apiMessages)
  ).length;

// Leaves out the largest tool results that don't fit: first what the model read, then what the steps show.
const fit = ({ parts, apiMessages }: AnswerContent): AnswerContent => {
  const content = { parts: [...parts], apiMessages: [...apiMessages] };
  const modelResults = apiMessages.flatMap((message, i) =>
    message.role === 'tool'
      ? [
          {
            size: message.content.length,
            leaveOut: () => {
              content.apiMessages[i] = { ...message, content: LEFT_OUT };
            },
          },
        ]
      : []
  );
  const shownResults = parts.flatMap((part, i) =>
    part.type === 'tool'
      ? [
          {
            size: JSON.stringify(part.toolInvocation.output ?? '').length,
            leaveOut: () => {
              content.parts[i] = {
                ...part,
                toolInvocation: { ...part.toolInvocation, output: LEFT_OUT },
              };
            },
          },
        ]
      : []
  );
  for (const results of [modelResults, shownResults]) {
    for (const { leaveOut } of results.sort((a, b) => b.size - a.size)) {
      if (byteLength(content) <= MAX_BYTES) {
        return content;
      }
      leaveOut();
    }
  }
  return content;
};

const USAGE_PART = 'data-usage';

const usagePart = (usage?: AnswerUsage): ChatMessagePart[] =>
  usage ? [{ type: USAGE_PART, data: usage }] : [];

const ALERT_RULES_PART = 'data-alert-rules';

const alertRulesPart = (uids: string[] = []): ChatMessagePart[] =>
  uids.length > 0 ? [{ type: ALERT_RULES_PART, data: uids }] : [];

// An exchange as PMM Server keeps it. The note says why the answer ends where it does.
export const toSavedExchange = (
  question: ChatMessage,
  answer: ChatMessage,
  note?: string
): Omit<ConversationMessage, 'exchangeId'>[] => {
  const { apiMessages: finishedMessages = [], usage } = answerData(answer);
  const { parts, apiMessages } = fit({
    parts: [
      ...answer.parts,
      ...(note ? [{ type: 'text' as const, text: note }] : []),
      ...usagePart(usage),
    ],
    apiMessages: finishedMessages,
  });
  return [
    {
      role: 'user',
      parts: JSON.stringify([
        ...question.parts,
        ...alertRulesPart(questionData(question).alertRuleUids),
      ]),
      apiMessages: '[]',
    },
    {
      role: 'assistant',
      parts: JSON.stringify(parts),
      apiMessages: JSON.stringify(apiMessages),
    },
  ];
};

const partSchema = z.discriminatedUnion('type', [
  z.object({ type: z.literal('text'), text: z.string() }),
  z.object({ type: z.literal('reasoning'), text: z.string() }),
  z.object({
    type: z.literal('tool'),
    toolInvocation: z.object({
      toolCallId: z.string(),
      toolName: z.string(),
      state: z.enum([
        'input-streaming',
        'input-available',
        'output-available',
        'output-error',
      ]),
      input: z.unknown().optional(),
      // A failed or stopped call has none.
      output: z.unknown().optional(),
      errorText: z.string().optional(),
    }),
  }),
]);

const apiMessagesSchema: z.ZodType<ApiMessage[]> = z.array(
  z.discriminatedUnion('role', [
    z.object({ role: z.literal('user'), content: z.string() }),
    z.object({
      role: z.literal('assistant'),
      content: z.string().nullable(),
      tool_calls: z
        .array(
          z.object({
            id: z.string(),
            type: z.literal('function'),
            function: z.object({ name: z.string(), arguments: z.string() }),
          })
        )
        .optional(),
    }),
    z.object({
      role: z.literal('tool'),
      tool_call_id: z.string(),
      content: z.string(),
    }),
  ])
);

const parseJson = (json: string): unknown => {
  try {
    return JSON.parse(json);
  } catch {
    return undefined;
  }
};

const parseList = (json: string): unknown[] => {
  const list = parseJson(json);
  return Array.isArray(list) ? list : [];
};

// The parts that the chat can show; a block that can't be drawn stays as a step.
const parseParts = (parts: unknown[]) =>
  parts.flatMap((item): ChatMessagePart[] => {
    const { data: part } = partSchema.safeParse(item);
    if (part?.type !== 'tool') {
      return part ? [{ ...part, state: 'done' }] : [];
    }
    const { toolInvocation } = part;
    return [
      {
        type: 'tool',
        toolInvocation:
          toolInvocation.toolName === SHOW_BLOCK_TOOL
            ? {
                ...toolInvocation,
                output: parseSnapshot(toolInvocation.output),
              }
            : toolInvocation,
      },
    ];
  });

const usagePartSchema = z.object({
  type: z.literal(USAGE_PART),
  data: answerUsageSchema,
});

const alertRulesPartSchema = z.object({
  type: z.literal(ALERT_RULES_PART),
  data: z.array(z.string().regex(ALERT_RULE_UID)),
});

// The data of the first part that fits.
const parseData = <T>(parts: unknown[], schema: z.ZodType<{ data: T }>) =>
  parts
    .map((part) => schema.safeParse(part).data?.data)
    .find((data) => data !== undefined);

const SAVED_ID = 'saved-';

// The messages of a saved chat, checked: they can come from another version of PMM.
export const toChatMessages = (
  messages: Omit<ConversationMessage, 'exchangeId'>[]
) =>
  messages.map(({ role, parts, apiMessages, createdAt }, i): ChatMessage => {
    const saved = parseList(parts);
    return {
      id: `${SAVED_ID}${i}`,
      role,
      createdAt,
      status: 'sent',
      parts: parseParts(saved),
      metadata: {
        apiMessages: apiMessagesSchema.safeParse(parseJson(apiMessages)).data,
        usage: parseData(saved, usagePartSchema),
        alertRuleUids: parseData(saved, alertRulesPartSchema),
      } satisfies AnswerData & QuestionData,
    };
  });
