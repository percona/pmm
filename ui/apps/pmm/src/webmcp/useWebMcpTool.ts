import type {} from '@w3c/webmcp-polyfill';
import { useEffect } from 'react';

// Registers a WebMCP tool while the calling component is mounted; pass a stable (memoized) tool.
export const useWebMcpTool = (tool: WebMCP.ModelContextTool | undefined) => {
  useEffect(() => {
    const context = document.modelContext;
    if (!tool || !context) {
      return;
    }

    const controller = new AbortController();
    context
      .registerTool(tool, { signal: controller.signal })
      .catch((err: unknown) => {
        // Unmounting before registration settles rejects it with an AbortError; nothing failed.
        if (controller.signal.aborted) {
          return;
        }
        // eslint-disable-next-line no-console
        console.warn(`[webmcp] registering ${tool.name} failed:`, err);
      });

    return () => controller.abort();
  }, [tool]);
};
