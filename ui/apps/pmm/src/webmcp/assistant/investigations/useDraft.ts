import type { ChatMessage } from '@mui/x-chat/headless';
import { useQuery } from '@tanstack/react-query';
import { useRefreshMyUsage } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { useId, useMemo } from 'react';
import { draftInvestigation, type SavedRecord } from './draft';
import { toValues } from './investigationForm';

// Asks the model once for a draft from the chat, as values of the form.
export const useDraft = (messages: ChatMessage[], saved?: SavedRecord) => {
  const id = useId();
  const timezone = useTimezone();
  const refreshMyUsage = useRefreshMyUsage();
  const { data, error, isPending } = useQuery({
    queryKey: ['assistant:investigation-draft', id],
    queryFn: ({ signal }) =>
      draftInvestigation(messages, { timezone, signal, saved }).finally(
        refreshMyUsage
      ),
    gcTime: 0,
    staleTime: Infinity,
  });
  const draft = useMemo(
    () => data && toValues(data, timezone),
    [data, timezone]
  );
  return { draft, error, isDrafting: isPending };
};
