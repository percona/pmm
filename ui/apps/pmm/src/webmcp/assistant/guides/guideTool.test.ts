import { describe, expect, it } from 'vitest';
import { GUIDE_TOPICS, GUIDES } from './guides';
import { createGuideTool } from './guideTool';

const run = (input: object) =>
  createGuideTool().execute(input, { signal: new AbortController().signal });

describe('pmm_ui_guide', () => {
  it.each(GUIDE_TOPICS)('returns the guide for %s', async (topic) => {
    await expect(run({ topic })).resolves.toEqual({
      output: { topic, guide: GUIDES[topic] },
      forModel: GUIDES[topic],
    });
  });

  // Each guide stays in the conversation and is sent again with every later question.
  it.each(GUIDE_TOPICS)('keeps the guide for %s short', (topic) => {
    expect(GUIDES[topic].length).toBeLessThan(1700);
  });

  it.each([{}, { topic: 'toString' }])('refuses %j', async (input) => {
    await expect(run(input)).rejects.toThrow(
      new Error(
        'topic must be one of slow_query, replication_lag, connections, locks, memory, disk'
      )
    );
  });
});
