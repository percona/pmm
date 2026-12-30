import { useMcpTools } from 'hooks/api/useMcp';
import { useMemo } from 'react';

// Titles of PMM's /mcp tools by name, for those that the steps have no wording for.
export const useToolTitles = () => {
  const { data: tools } = useMcpTools();
  return useMemo(
    () => new Map(tools?.map(({ name, title }) => [name, title ?? ''])),
    [tools]
  );
};
