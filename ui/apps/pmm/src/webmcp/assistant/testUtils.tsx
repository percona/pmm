import { fireEvent, render, screen } from '@testing-library/react';
import type { FrontendSettings } from 'types/settings.types';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import {
  LocationProbe,
  wrapWithQueryProvider,
  wrapWithSettings,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { expect, vi } from 'vitest';
import { Assistant } from './Assistant';
import { AssistantProvider, useAssistant } from './assistantContext';

export const event = (delta: object, finish_reason: string | null) =>
  `data: ${JSON.stringify({ choices: [{ delta, finish_reason }] })}\n\n`;

export const callTool = (name: string, input: object) =>
  event(
    {
      tool_calls: [
        {
          index: 0,
          id: `${name}-${JSON.stringify(input)}`,
          function: { name, arguments: JSON.stringify(input) },
        },
      ],
    },
    'tool_calls'
  );

// Scripts the next replies of the model, and "Done." after them.
export const answerWith = (...replies: string[]) => {
  const queue = [...replies, event({ content: 'Done.' }, 'stop')];
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(queue.shift()))
  );
};

// A question as the model gets it, with the time it was asked.
export const asked = (question: string, note = '') =>
  expect.stringMatching(
    new RegExp(
      `^${[question, '(Asked at TIME, UTC.)', ...(note ? [note] : [])]
        .join('\n\n')
        .replace(/[.?()]/g, '\\$&')
        .replace('TIME', '\\S+')}$`
    )
  );

export const answered = () => screen.findByText('Done.');

// What pages outside the panel do with it.
const Page = () => {
  const { ask } = useAssistant();
  return (
    <>
      <button onClick={() => ask('From the page')}>Ask from the page</button>
      <button onClick={() => ask('How is db1?', { asPage: true })}>
        Ask for a page
      </button>
    </>
  );
};

export const renderAssistant = (user = TEST_USER_ADMIN, path = '/') =>
  render(
    <TestWrapper
      userContext={{ isLoading: false, user }}
      routerProps={{ initialEntries: [path] }}
    >
      {wrapWithQueryProvider(
        wrapWithSettings(
          <AssistantProvider>
            <Page />
            <Assistant />
          </AssistantProvider>,
          {
            frontend: {
              exploreEnabled: true,
              datasources: { Metrics: { uid: 'uid1' } },
            } as unknown as FrontendSettings,
          }
        )
      )}
      <LocationProbe />
    </TestWrapper>
  );

export const openPanel = () =>
  fireEvent.click(screen.getByTestId('pmm-assistant-open'));

export const sendInPanel = (text: string) => {
  const input = screen.getByRole('textbox');
  fireEvent.change(input, { target: { value: text } });
  fireEvent.keyDown(input, { key: 'Enter' });
};

export const questions = () =>
  screen
    .queryAllByRole('article', { name: /You/ })
    .map(({ textContent }) => textContent);

// The chat observes its size, which jsdom doesn't have.
export const stubResizeObserver = () =>
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  );
