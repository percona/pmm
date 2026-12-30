import type { ChatMessage, ChatMessagePart } from '@mui/x-chat/headless';
import type { ConversationMessage } from 'types/assistant.types';
import { z } from 'zod';
import { parseSnapshot } from '../blocks/parseSnapshot';
import { SHOW_BLOCK_TOOL } from '../blocks/showBlockTool';
import type { ApiMessage } from '../chatCompletionsAdapter';
import { type AnswerData, answerData, LEFT_OUT } from './modelHistory';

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

// An exchange as PMM Server keeps it. The note says why the answer ends where it does.
export const toSavedExchange = (
  question: ChatMessage,
  answer: ChatMessage,
  note?: string
): Omit<ConversationMessage, 'exchangeId'>[] => {
  const { parts, apiMessages } = fit({
    parts: note
      ? [...answer.parts, { type: 'text', text: note }]
      : answer.parts,
    apiMessages: answerData(answer).apiMessages ?? [],
  });
  return [
    {
      role: 'user',
      parts: JSON.stringify(question.parts),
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

// The parts that the chat can show; a block that can't be drawn stays as a step.
const parseParts = (json: string): ChatMessagePart[] => {
  const parts = parseJson(json);
  return (Array.isArray(parts) ? parts : []).flatMap(
    (item): ChatMessagePart[] => {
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
    }
  );
};

const SAVED_ID = 'saved-';

// Whether the message was in the chat when it opened.
export const isRestored = ({ id }: ChatMessage) => id.startsWith(SAVED_ID);

// The messages of a saved chat, checked: they can come from another version of PMM.
export const toChatMessages = (
  messages: Omit<ConversationMessage, 'exchangeId'>[]
) =>
  messages.map(
    ({ role, parts, apiMessages, createdAt }, i): ChatMessage => ({
      id: `${SAVED_ID}${i}`,
      role,
      createdAt,
      status: 'sent',
      parts: parseParts(parts),
      metadata: {
        apiMessages: apiMessagesSchema.safeParse(parseJson(apiMessages)).data,
      } satisfies AnswerData,
    })
  );
