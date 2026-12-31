import type { ChatMessage } from '@mui/x-chat/headless';
import { z } from 'zod';
import { toRouterPath } from '../../uiState';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { parseSnapshot } from '../blocks/parseSnapshot';
import { SHOW_BLOCK_TOOL } from '../blocks/showBlockTool';
import { toBlockInput } from '../blocks/toBlockInput';
import { isPageTool } from '../pages/toolNames';
import type { PmmPage } from '../pmmPage';
import { rawText } from '../steps/rawText';
import { isToolStep, sourcesFromParts, stepLabel } from '../steps/steps';

// Of the input and of the output of a step, as much as the chat shows of them.
const MAX_RAW = 10_000;
const PAGE_TOOL = /^pmm_ui_/;

const time = z.iso.datetime({ offset: true });

const pageSchema: z.ZodType<PmmPage> = z.union([
  z.object({
    label: z.string(),
    // Another user can have written it.
    path: z.string().transform((path, context) => {
      const checked = toRouterPath(path);
      if (!checked) {
        context.addIssue({ code: 'custom', message: 'not a path of PMM' });
        return z.NEVER;
      }
      return checked;
    }),
  }),
  z.object({
    label: z.string(),
    explore: z.object({
      exprs: z.array(z.string()).min(1),
      from: time,
      to: time,
      instant: z.boolean().optional(),
    }),
  }),
]);

const stepSchema = z.object({
  type: z.literal('step'),
  at: time.optional(),
  label: z.string(),
  state: z.enum(['done', 'empty']),
  reason: z.string().optional(),
  code: z.string().optional(),
  period: z
    .object({
      from: z.string(),
      to: z.string(),
      fetchedAt: time.optional(),
    })
    .optional(),
  page: pageSchema.optional().catch(undefined),
  input: z.string(),
  output: z.string(),
});

// A step of "How this answer was made", with its input and output as text.
export type EvidenceStep = z.output<typeof stepSchema>;

export interface EvidenceBlock {
  type: 'block';
  snapshot: BlockSnapshot;
}

export type EvidenceItem = EvidenceBlock | EvidenceStep;

const cut = (value: unknown) => rawText(value).slice(0, MAX_RAW);

interface EvidenceOptions {
  titles?: Map<string, string>;
  // The blocks of the pages that the answers made, by the ID of the call.
  pageBlocks?: Map<string, BlockSnapshot[]>;
}

// What the answers of a chat rest on: the blocks they drew, and the calls that read data.
export const evidenceFromMessages = (
  messages: ChatMessage[],
  { titles, pageBlocks }: EvidenceOptions = {}
): EvidenceItem[] =>
  messages.flatMap(({ parts, createdAt }) => {
    const steps = new Map(
      sourcesFromParts(parts, { titles })
        .filter(isToolStep)
        .map((step) => [step.id, step])
    );
    return parts.flatMap((part): EvidenceItem[] => {
      if (part.type !== 'tool') {
        return [];
      }
      const { toolName, toolCallId, output } = part.toolInvocation;
      if (toolName === SHOW_BLOCK_TOOL) {
        return output
          ? [{ type: 'block', snapshot: output as BlockSnapshot }]
          : [];
      }
      if (isPageTool(toolName)) {
        return (pageBlocks?.get(toolCallId) ?? []).map((snapshot) => ({
          type: 'block',
          snapshot,
        }));
      }
      const step = steps.get(toolCallId);
      if (
        !step ||
        (step.state !== 'done' && step.state !== 'empty') ||
        // The other tools of the page read no data.
        PAGE_TOOL.test(toolName)
      ) {
        return [];
      }
      const { state, reason, code, period, page } = step;
      return [
        {
          type: 'step',
          at: createdAt,
          label: stepLabel(step),
          state,
          reason,
          code,
          period,
          page,
          input: cut(step.input),
          output: cut(step.output),
        },
      ];
    });
  });

// Tells the evidence of a chat apart, whatever its data and its times: a chat read again can have others.
const keyOf = (item: EvidenceItem) => {
  if (item.type === 'step') {
    return JSON.stringify([item.label, item.input]);
  }
  const {
    period_from: _,
    period_to: __,
    ...input
  } = toBlockInput(item.snapshot);
  return JSON.stringify(input);
};

// The evidence to choose from for an update, in the order of the chat, and what is chosen at first: all that is saved, and
// the blocks of the newer answers. What the author left out before stays out.
export const evidenceForUpdate = (
  saved: EvidenceItem[],
  older: EvidenceItem[],
  newer: EvidenceItem[]
) => {
  const rest = [...saved];
  const known = older.map((item) => {
    const at = rest.findIndex((other) => keyOf(other) === keyOf(item));
    return at < 0 ? item : rest.splice(at, 1)[0];
  });
  return {
    items: [...rest, ...known, ...newer],
    chosen: [...saved, ...newer.filter(({ type }) => type === 'block')],
  };
};

// Not shown: how many finished answers of its chat an investigation has taken in.
const answersSchema = z.object({
  type: z.literal('answers'),
  count: z.number().int().nonnegative(),
});

export const toEvidenceJson = (
  items: EvidenceItem[],
  answers: number,
  // Of another version of PMM, which knows them.
  unreadable: unknown[] = []
) =>
  JSON.stringify([
    ...items,
    ...unreadable,
    { type: 'answers', count: answers } satisfies z.output<
      typeof answersSchema
    >,
  ]);

const itemSchema: z.ZodType<EvidenceItem> = z.union([
  stepSchema,
  z.object({
    type: z.literal('block'),
    snapshot: z.unknown().transform((value, context) => {
      const snapshot = parseSnapshot(value);
      if (!snapshot) {
        context.addIssue({ code: 'custom', message: 'not a block' });
        return z.NEVER;
      }
      return snapshot;
    }),
  }),
]);

// The evidence of a saved investigation, checked: another user or another version of PMM can have written it.
export const parseEvidence = (json: string) => {
  const all = JSON.parse(json) as unknown[];
  const items: EvidenceItem[] = [];
  const unreadable: unknown[] = [];
  let answers = 0;
  for (const item of all) {
    const { data } = itemSchema.safeParse(item);
    const { data: marker } = answersSchema.safeParse(item);
    if (data) {
      items.push(data);
    } else if (marker) {
      answers = marker.count;
    } else {
      unreadable.push(item);
    }
  }
  return { items, answers, unreadable };
};
