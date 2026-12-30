import type { PanelTool } from '../chatCompletionsAdapter';
import { GUIDE_TOPICS, GUIDES, type GuideTopic } from './guides';

export const GUIDE_TOOL = 'pmm_ui_guide';

const isTopic = (topic: unknown): topic is GuideTopic =>
  GUIDE_TOPICS.some((known) => known === topic);

export const createGuideTool = (): PanelTool => ({
  name: GUIDE_TOOL,
  description:
    'How to investigate one kind of problem with the PMM tools: the steps, the metric names of MySQL, PostgreSQL and MongoDB, what the values mean, what to draw and what to recommend. Call it before the other tools when the user asks why something is slow or what is wrong, or asks for a check.',
  inputSchema: {
    type: 'object',
    properties: {
      topic: {
        type: 'string',
        enum: GUIDE_TOPICS,
        description:
          'slow_query also covers high load; disk covers space and speed.',
      },
    },
    required: ['topic'],
  },
  execute: async (input) => {
    const { topic } = input as { topic?: unknown };
    if (!isTopic(topic)) {
      throw new Error(`topic must be one of ${GUIDE_TOPICS.join(', ')}`);
    }
    return { output: { topic, guide: GUIDES[topic] }, forModel: GUIDES[topic] };
  },
});
