import { AssistantStep } from 'types/home.types';
import { groupSteps, stepLabel } from './steps';

const step = (tool: string, ok = true, summary = ''): AssistantStep => ({
  tool,
  ok,
  summary,
});

describe('stepLabel', () => {
  it('translates known tools', () => {
    expect(stepLabel(step('pmm_inventory'), {})).toBe('Listed the services');
    expect(stepLabel(step('pmm_query_metrics'), {})).toBe('Queried metrics');
  });

  it('names an added block by its title on the page', () => {
    expect(
      stepLabel(step('view_put_block', true, 'Added block b1.'), {
        b1: 'Active sessions',
      })
    ).toBe('Added "Active sessions"');
  });

  it('falls back to a generic text when the block has no title', () => {
    expect(
      stepLabel(step('view_put_block', false, 'block needs a query'), {})
    ).toBe('Added a block');
  });

  it('shows an unknown tool by its name', () => {
    expect(stepLabel(step('foo_tool'), {})).toBe('foo_tool');
  });
});

describe('groupSteps', () => {
  it('joins consecutive steps of the same tool', () => {
    const steps = [
      ...Array.from({ length: 4 }, () => step('pmm_query_metrics', false)),
      step('pmm_query_metrics'),
      step('pmm_query_metrics'),
    ];

    expect(groupSteps(steps, {})).toEqual([
      {
        label: 'Queried metrics',
        count: 6,
        failed: 4,
        lastOk: true,
        steps,
      },
    ]);
  });

  it('keeps consecutive puts of different blocks in different groups', () => {
    const groups = groupSteps(
      ['a', 'b', 'c'].map((id) =>
        step('view_put_block', true, `Added block ${id}.`)
      ),
      { a: 'A', b: 'B', c: 'C' }
    );

    expect(groups.map((g) => [g.label, g.count])).toEqual([
      ['Added "A"', 1],
      ['Added "B"', 1],
      ['Added "C"', 1],
    ]);
  });

  it('keeps different tools in different groups', () => {
    const groups = groupSteps(
      [step('pmm_inventory'), step('pmm_query_metrics'), step('pmm_inventory')],
      {}
    );

    expect(groups.map((g) => g.label)).toEqual([
      'Listed the services',
      'Queried metrics',
      'Listed the services',
    ]);
  });
});
