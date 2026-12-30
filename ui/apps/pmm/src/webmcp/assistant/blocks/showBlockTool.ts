import { getMetricsDatasourceUid } from 'api/metrics';
import { isAxiosError } from 'axios';
import type { PanelTool } from '../chatCompletionsAdapter';
import { loadBlock } from './loadBlock';
import { BLOCK_INPUT_SCHEMA, parseBlock } from './parseBlock';
import { summarizeBlock } from './summarizeBlock';

export const SHOW_BLOCK_TOOL = 'pmm_ui_show_block';
const MAX_BLOCKS = 8;
const MAX_REASON = 300;

export const TYPES_DESCRIPTION =
  'timeseries (1 to 4 MetricsQL queries over time, with an optional threshold line), stat (one number with its trend), bars (one value per value of a label), top_queries (the top queries of a service in Query Analytics), query (one query of Query Analytics with its numbers), problems (what needs attention now, for all services or one).';

const DESCRIPTION = `Draw one block in your answer. PMM runs its queries once with the user's permissions and shows the result in the chat; a block whose queries fail or return no data is not drawn, and the error says why.
Types: ${TYPES_DESCRIPTION}
At most ${MAX_BLOCKS} blocks per answer.`;

// The reason in PMM's or VictoriaMetrics' answer, without the query that VictoriaMetrics quotes back.
export const failureReason = (err: unknown) => {
  if (!isAxiosError<{ error?: string; message?: string }>(err)) {
    return err;
  }
  const body = err.response?.data;
  const reason = (body?.error ?? body?.message ?? err.message).replace(
    /^error when executing query=.* (on the time range|for) \([^)]*\): /s,
    ''
  );
  return new Error(`the query failed: ${reason.slice(0, MAX_REASON)}`);
};

// Create one for each answer: it counts the blocks it draws.
export const createShowBlockTool = (): PanelTool => {
  let drawn = 0;
  let datasourceUid: string | undefined;

  return {
    name: SHOW_BLOCK_TOOL,
    description: DESCRIPTION,
    inputSchema: BLOCK_INPUT_SCHEMA,
    execute: async (input, { signal }) => {
      if (drawn >= MAX_BLOCKS) {
        throw new Error(
          `this answer already has ${MAX_BLOCKS} blocks, the most it can have`
        );
      }
      const { block, period } = parseBlock(input, new Date());
      try {
        const snapshot = await loadBlock(block, {
          period,
          signal,
          getDatasourceUid: async () =>
            (datasourceUid ??= await getMetricsDatasourceUid()),
        });
        drawn += 1;
        return { output: snapshot, forModel: summarizeBlock(snapshot) };
      } catch (err) {
        throw failureReason(err);
      }
    },
  };
};
