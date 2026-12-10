import { AssistantStep, Block } from 'types/home.types';

const LABELS: Record<string, string> = {
  pmm_inventory: 'Listed the services',
  pmm_catalog: 'Looked up the metrics catalog',
  pmm_list_metrics: 'Looked up metric names',
  pmm_query_metrics: 'Queried metrics',
  pmm_service_health: 'Read the health signals',
  pmm_problems: 'Checked what needs attention',
  pmm_top_queries: 'Read Query Analytics',
  pmm_query_detail: "Read a query's details",
  view_set_title: 'Set the title',
  view_set_range: "Set the page's time range",
  view_remove_block: 'Removed a block',
};

// The server's summary of a successful put is "Added block <id>." or "Replaced block <id>.".
const BLOCK_ID = /^(?:Added|Replaced) block (.+)\.$/;

export interface StepGroup {
  label: string;
  count: number;
  failed: number;
  lastOk: boolean;
  steps: AssistantStep[];
}

export function stepLabel(
  step: AssistantStep,
  titles: Record<string, string>
): string {
  if (step.tool === 'view_put_block') {
    const id = BLOCK_ID.exec(step.summary)?.[1];
    const title = id ? titles[id] : undefined;
    return title ? `Added "${title}"` : 'Added a block';
  }
  return LABELS[step.tool] ?? step.tool;
}

export function groupSteps(
  steps: AssistantStep[],
  titles: Record<string, string>
): StepGroup[] {
  const groups: StepGroup[] = [];
  let previousTool = '';
  for (const step of steps) {
    const last = groups.at(-1);
    if (last && previousTool === step.tool) {
      last.count += 1;
      last.failed += step.ok ? 0 : 1;
      last.lastOk = step.ok;
      last.steps.push(step);
    } else {
      groups.push({
        label: stepLabel(step, titles),
        count: 1,
        failed: step.ok ? 0 : 1,
        lastOk: step.ok,
        steps: [step],
      });
    }
    previousTool = step.tool;
  }
  return groups;
}

export function stepTitles(blocks: Block[] = []): Record<string, string> {
  const titles: Record<string, string> = {};
  for (const block of blocks) {
    if (block.title) {
      titles[block.id] = block.title;
    }
  }
  return titles;
}
