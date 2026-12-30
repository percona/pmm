import { render, screen } from '@testing-library/react';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { BlockSnapshot } from './blocks/blocks.types';
import { stat } from './blocks/testSnapshots';
import { EvidenceList } from './investigations/EvidenceList';
import {
  answered,
  answerWith,
  callTool,
  openPanel,
  renderAssistant,
  sendInPanel,
  stubResizeObserver,
} from './testUtils';

const FALLBACK = 'PMM could not show this item.';

vi.mock('api/assistant');
vi.mock(import('hooks/api/useAssistant'), async (importOriginal) => ({
  ...(await importOriginal()),
  useAssistantSettings: () =>
    ({ data: { enabled: true, model: 'm' } }) as never,
}));
vi.mock('api/problems');
vi.mock('api/metrics', () => ({
  getMetricsDatasourceUid: async () => 'uid1',
  queryInstant: async () => [{ labels: {}, value: 42 }],
  queryRange: async () => [],
}));
vi.mock('hooks/api/useMcp', () => ({ useMcpTools: () => ({ data: [] }) }));
vi.mock('../WebMcpTools', () => ({ useWebMcpEnabled: () => true }));
vi.mock(import('./blocks/BlockCard'), async (importOriginal) => ({
  ...(await importOriginal()),
  BlockCard: ({ snapshot }: { snapshot?: BlockSnapshot }) => {
    if (snapshot?.title === 'Broken') {
      throw new Error('a block that breaks');
    }
    return <div>{snapshot?.title}</div>;
  },
}));
vi.mock('./steps/Sources', () => ({
  Sources: () => {
    throw new Error('steps that break');
  },
}));

beforeEach(() => {
  window.sessionStorage.clear();
  stubResizeObserver();
  // React logs what a boundary catches.
  vi.spyOn(console, 'error').mockImplementation(() => {});
  Object.defineProperty(document, 'modelContext', {
    value: { getTools: async () => [], executeTool: vi.fn() },
    configurable: true,
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, 'modelContext');
});

it('keeps an answer when its block and its steps can not be drawn', async () => {
  answerWith(
    callTool('pmm_ui_show_block', {
      type: 'stat',
      title: 'Broken',
      query: 'up',
    })
  );
  renderAssistant();
  openPanel();
  sendInPanel('Why?');

  expect(await answered()).toBeInTheDocument();
  expect(await screen.findAllByText(FALLBACK)).toHaveLength(2);
  expect(
    await screen.findByRole('button', { name: 'Save as investigation' })
  ).toBeInTheDocument();
});

it('keeps the other evidence when one item can not be drawn', () => {
  render(
    <TestWrapper>
      {wrapWithQueryProvider(
        <EvidenceList
          items={[
            { type: 'block', snapshot: { ...stat, title: 'Broken' } },
            { type: 'block', snapshot: { ...stat, title: 'Uptime' } },
          ]}
        />
      )}
    </TestWrapper>
  );

  expect(screen.getByText(FALLBACK)).toBeInTheDocument();
  expect(screen.getByText('Uptime')).toBeInTheDocument();
});
