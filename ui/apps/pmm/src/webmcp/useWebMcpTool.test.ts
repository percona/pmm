import { renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useWebMcpTool } from './useWebMcpTool';

const tool: WebMCP.ModelContextTool = {
  name: 'pmm_test',
  description: 'test',
  execute: () => 'ok',
};

const installContext = () => {
  const registerTool = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(document, 'modelContext', {
    configurable: true,
    value: { registerTool },
  });
  return registerTool;
};

afterEach(() => {
  Reflect.deleteProperty(document, 'modelContext');
});

describe('useWebMcpTool', () => {
  it('registers the tool and unregisters it on unmount', () => {
    const registerTool = installContext();

    const { unmount } = renderHook(() => useWebMcpTool(tool));

    expect(registerTool).toHaveBeenCalledTimes(1);
    const [registered, options] = registerTool.mock.calls[0];
    expect(registered).toBe(tool);
    expect(options.signal.aborted).toBe(false);

    unmount();
    expect(options.signal.aborted).toBe(true);
  });

  it('stays quiet when unmounting aborts a pending registration', async () => {
    const registerTool = installContext();
    registerTool.mockImplementation(
      (_tool, { signal }: { signal: AbortSignal }) =>
        new Promise((_resolve, reject) =>
          signal.addEventListener('abort', () =>
            reject(new DOMException('aborted', 'AbortError'))
          )
        )
    );
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});

    const { unmount } = renderHook(() => useWebMcpTool(tool));
    unmount();
    await Promise.resolve();
    await Promise.resolve();

    expect(warn).not.toHaveBeenCalled();
    warn.mockRestore();
  });

  it('warns when registration fails while mounted', async () => {
    const registerTool = installContext();
    registerTool.mockRejectedValue(new Error('duplicate name'));
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});

    renderHook(() => useWebMcpTool(tool));
    await vi.waitFor(() => expect(warn).toHaveBeenCalledTimes(1));
    warn.mockRestore();
  });

  it('does nothing without a model context or a tool', () => {
    expect(() => renderHook(() => useWebMcpTool(tool))).not.toThrow();

    const registerTool = installContext();
    renderHook(() => useWebMcpTool(undefined));
    expect(registerTool).not.toHaveBeenCalled();
  });
});
