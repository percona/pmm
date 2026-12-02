import { describe, it, expect, vi, beforeEach } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
import messenger from 'lib/messenger';
import { wrapWithGrafana, wrapWithRouter } from 'utils/testUtils';
import { useLinkWithVariables } from './useLinkWithVariables';

vi.mock('lib/messenger', () => ({
  default: { sendMessageWithResult: vi.fn() },
}));

const CURRENT =
  '/graph/d/mysql-instance-summary/mysql-instance-summary?from=now-1h&to=now&var-service_name=mysql-1';
const TARGET = '/graph/d/node-cpu/cpu-utilization';

const render = (grafanaReady: boolean) =>
  renderHook(() => useLinkWithVariables(TARGET), {
    wrapper: ({ children }) =>
      wrapWithRouter(wrapWithGrafana(children, { grafanaReady }), {
        initialEntries: [CURRENT],
      }),
  });

describe('useLinkWithVariables', () => {
  beforeEach(() => {
    vi.mocked(messenger.sendMessageWithResult).mockReset();
  });

  it('should keep the time range before Grafana is ready', () => {
    const { result } = render(false);

    expect(result.current).toBe(`${TARGET}?from=now-1h&to=now`);
    expect(messenger.sendMessageWithResult).not.toHaveBeenCalled();
  });

  it('should keep the time range while Grafana resolves the link', () => {
    vi.mocked(messenger.sendMessageWithResult).mockReturnValue(
      new Promise(() => {})
    );
    const { result } = render(true);

    expect(result.current).toBe(`${TARGET}?from=now-1h&to=now`);
  });

  it('should keep the time range when Grafana returns the link unexpanded', async () => {
    vi.mocked(messenger.sendMessageWithResult).mockResolvedValue({
      url: '/d/node-cpu/cpu-utilization',
    });
    const { result } = render(true);

    await waitFor(() =>
      expect(messenger.sendMessageWithResult).toHaveBeenCalled()
    );
    // let the resolved link land in state
    await act(async () => {});
    expect(result.current).toBe(`${TARGET}?from=now-1h&to=now`);
  });

  it('should follow a link that is not a dashboard when it changes', () => {
    const { result, rerender } = renderHook(
      ({ url }) => useLinkWithVariables(url),
      {
        initialProps: { url: '/pmm-ui/operations' },
        wrapper: ({ children }) =>
          wrapWithRouter(wrapWithGrafana(children, { grafanaReady: true }), {
            initialEntries: [CURRENT],
          }),
      }
    );

    rerender({ url: '/pmm-ui/extensions/mysql-backups' });

    expect(result.current).toBe('/pmm-ui/extensions/mysql-backups');
  });

  it('should not render again for a link that is not a dashboard', () => {
    let renders = 0;

    renderHook(
      () => {
        renders++;
        return useLinkWithVariables('/pmm-ui/inventory');
      },
      {
        wrapper: ({ children }) =>
          wrapWithRouter(wrapWithGrafana(children, { grafanaReady: true }), {
            initialEntries: [CURRENT],
          }),
      }
    );

    expect(renders).toBe(1);
  });

  it('should follow a link that becomes a dashboard before Grafana is ready', () => {
    const { result, rerender } = renderHook(
      ({ url }) => useLinkWithVariables(url),
      {
        initialProps: { url: '/pmm-ui/operations' },
        wrapper: ({ children }) =>
          wrapWithRouter(wrapWithGrafana(children, { grafanaReady: false }), {
            initialEntries: [CURRENT],
          }),
      }
    );

    rerender({ url: TARGET });

    expect(result.current).toBe(`${TARGET}?from=now-1h&to=now`);
  });

  it('should follow a link that becomes a dashboard while Grafana resolves it', () => {
    vi.mocked(messenger.sendMessageWithResult).mockReturnValue(
      new Promise(() => {})
    );
    const { result, rerender } = renderHook(
      ({ url }) => useLinkWithVariables(url),
      {
        initialProps: { url: '/pmm-ui/operations' },
        wrapper: ({ children }) =>
          wrapWithRouter(wrapWithGrafana(children, { grafanaReady: true }), {
            initialEntries: [CURRENT],
          }),
      }
    );

    rerender({ url: TARGET });

    expect(result.current).toBe(`${TARGET}?from=now-1h&to=now`);
  });

  it('should drop a link Grafana expanded for a previous target', async () => {
    let resolveFirst: (value: { url: string }) => void = () => {};
    vi.mocked(messenger.sendMessageWithResult)
      .mockReturnValueOnce(new Promise((resolve) => (resolveFirst = resolve)))
      .mockReturnValue(new Promise(() => {}));
    const OTHER = '/graph/d/node-memory/memory-details';
    const { result, rerender } = renderHook(
      ({ url }) => useLinkWithVariables(url),
      {
        initialProps: { url: TARGET },
        wrapper: ({ children }) =>
          wrapWithRouter(wrapWithGrafana(children, { grafanaReady: true }), {
            initialEntries: [CURRENT],
          }),
      }
    );

    rerender({ url: OTHER });
    await act(async () =>
      resolveFirst({ url: '/d/node-cpu/cpu-utilization?var-node_name=node-1' })
    );

    expect(result.current).toBe(`${OTHER}?from=now-1h&to=now`);
  });

  it('should use the link Grafana expanded', async () => {
    vi.mocked(messenger.sendMessageWithResult).mockResolvedValue({
      url: '/d/node-cpu/cpu-utilization?from=now-1h&to=now&var-node_name=node-1',
    });
    const { result } = render(true);

    await waitFor(() =>
      expect(result.current).toBe(
        `${TARGET}?from=now-1h&to=now&var-node_name=node-1`
      )
    );
  });
});
