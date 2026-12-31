import { render, waitFor } from '@testing-library/react';
import { createPage, getPage } from 'api/assistant';
import { AuthContext } from 'contexts/auth';
import { GrafanaContext } from 'contexts/grafana';
import { createRef, type FC } from 'react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CONTENT, PAGE } from './assistant/pages/testPage';
import { WebMcpTools } from './WebMcpTools';

vi.mock('api/assistant');
vi.mock('@w3c/webmcp-polyfill', () => ({ installWebMCP: vi.fn() }));
vi.mock('hooks/api/useMcp', () => ({ useMcpTools: () => ({ data: [] }) }));
vi.mock('hooks/api/useSettings', () => ({
  useReadonlySettings: () => ({ data: { mcpEnabled: true } }),
}));

const QAN = '/graph/d/pmm-qan/pmm-query-analytics';
const tools = new Map<string, WebMCP.ModelContextTool>();
let path = '';

const Path: FC = () => {
  const { pathname, search } = useLocation();
  path = pathname + search;
  return null;
};

const setup = async (initialPath: string) => {
  const frameRef = createRef<HTMLIFrameElement>();
  render(
    <MemoryRouter initialEntries={[initialPath]}>
      <AuthContext.Provider
        value={{ isLoading: false, isLoggedIn: true, isAnonymous: false }}
      >
        <GrafanaContext.Provider
          value={{
            grafanaReady: true,
            isFrameLoaded: true,
            isOnGrafanaPage: true,
            isFullScreen: false,
            frameRef,
          }}
        >
          <iframe ref={frameRef} title="grafana" />
          {wrapWithQueryProvider(<WebMcpTools />)}
          <Path />
        </GrafanaContext.Provider>
      </AuthContext.Provider>
    </MemoryRouter>
  );
  await waitFor(() => expect(tools.has('pmm_ui_set_time_range')).toBe(true));
  return frameRef.current!;
};

const run = (name: string, input: object = {}) =>
  tools
    .get(name)!
    .execute(
      input as Record<string, unknown>,
      { signal: new AbortController().signal } as Parameters<
        WebMCP.ModelContextTool['execute']
      >[1]
    );
const setTimeRange = (input: object) => run('pmm_ui_set_time_range', input);

beforeEach(() => {
  vi.stubGlobal('isSecureContext', true);
  Object.defineProperty(document, 'modelContext', {
    configurable: true,
    value: {
      registerTool: (tool: WebMCP.ModelContextTool) => {
        tools.set(tool.name, tool);
        return Promise.resolve();
      },
    },
  });
});

afterEach(() => {
  tools.clear();
  vi.unstubAllGlobals();
  Reflect.deleteProperty(document, 'modelContext');
});

describe('pmm_ui_set_time_range', () => {
  it('reloads Query Analytics at the new range when a query is selected, so its details stay open', async () => {
    const frame = await setup(
      `${QAN}?from=now-1h&to=now&filter_by=42&query_selected=true`
    );

    const result = setTimeRange({ from: 'now-6h', to: 'now' });

    const target = `${QAN}?from=now-6h&to=now&filter_by=42&query_selected=true`;
    expect(result).toEqual({ navigated_to: target });
    await waitFor(() => expect(path).toBe(target));
    expect(frame.getAttribute('src')).toBe(target);
  });

  it.each([
    ['Query Analytics without a selected query', `${QAN}?from=now-1h&to=now`],
    ['a dashboard', '/graph/d/node-summary/node?from=now-1h&to=now'],
  ])('changes the range of %s without a reload', async (_name, initial) => {
    const frame = await setup(initial);

    setTimeRange({ from: 'now-6h', to: 'now' });

    await waitFor(() => expect(path).toBe(initial.replace('now-1h', 'now-6h')));
    expect(frame.getAttribute('src')).toBeNull();
  });

  it('takes times with an offset, which the links of Grafana do not have', async () => {
    await setup('/graph/d/node-summary/node?from=now-1h&to=now');

    setTimeRange({
      from: '2026-12-30T22:00:00-03:00',
      to: '2026-12-31T02:00:00Z',
    });

    await waitFor(() =>
      expect(path).toBe(
        '/graph/d/node-summary/node?from=1798678800000&to=1798682400000'
      )
    );
  });

  it('answers an error when no dashboard is open', async () => {
    await setup('/inventory/services');

    expect(setTimeRange({ from: 'now-6h', to: 'now' })).toMatchObject({
      error: 'invalid_input',
      message: 'No dashboard is open. Open one with pmm_ui_navigate first.',
    });
    expect(path).toBe('/inventory/services');
  });
});

describe('pages of the assistant', () => {
  it('describes the open page with its blocks', async () => {
    vi.mocked(getPage).mockResolvedValue(PAGE);
    await setup('/assistant/pages/p1');

    expect(await run('pmm_ui_current_view')).toMatchObject({
      page: 'assistant_page',
      assistant_page_id: 'p1',
      assistant_page: {
        title: 'Overview',
        version: 'p1-3',
        ...CONTENT,
      },
    });
  });

  it('leaves out the texts that the user may not read any more', async () => {
    vi.mocked(getPage).mockResolvedValue({ ...PAGE, beyondAccess: true });
    await setup('/assistant/pages/p1');

    const view = await run('pmm_ui_current_view');

    expect(JSON.stringify(view)).not.toContain('db1 is slow.');
    expect(view).toMatchObject({
      assistant_page: {
        blocks: [
          { id: 'b1', note: expect.stringMatching(/^The text is left out: /) },
          ...CONTENT.blocks.slice(1),
        ],
      },
    });
  });

  it('describes the view without a page that can not be read', async () => {
    vi.mocked(getPage).mockRejectedValue(new Error('no such page'));
    await setup('/assistant/pages/p1');

    expect(await run('pmm_ui_current_view')).toMatchObject({
      assistant_page_id: 'p1',
      assistant_page_error: 'no such page',
    });
  });

  it('lets any agent make a page, and says that the tool is not read-only', async () => {
    vi.mocked(createPage).mockResolvedValue(PAGE);
    await setup('/settings');

    const result = await run('pmm_ui_create_page', {
      title: 'Overview',
      blocks: [{ type: 'text', text: 'All good.' }],
    });

    expect(result).toMatchObject({ page_id: 'p1' });
    await waitFor(() => expect(path).toBe('/assistant/pages/p1'));
    expect(tools.get('pmm_ui_create_page')?.annotations).toEqual({
      readOnlyHint: false,
      untrustedContentHint: true,
    });
  });

  it('answers an error that the agent can read', async () => {
    await setup('/settings');

    expect(
      await run('pmm_ui_edit_page', { version: 'p1-3', title: 'New' })
    ).toEqual({
      error: 'page_not_saved',
      retryable: false,
      message:
        'no page is open. Open one with pmm_ui_navigate, or make one with pmm_ui_create_page.',
    });
  });
});
