import {
  keepPreviousData,
  skipToken,
  useMutation,
  useQuery,
  useQueryClient,
  type UseQueryOptions,
} from '@tanstack/react-query';
import {
  changeAssistantSettings,
  createInvestigation,
  createPage,
  createPin,
  createShare,
  deleteAllConversations,
  deleteConversation,
  deleteInvestigation,
  deletePage,
  deletePin,
  deleteShare,
  getAssistantSettings,
  getConversation,
  getInvestigation,
  getMyUsage,
  getPage,
  getShare,
  getUsage,
  listPages,
  listPins,
  listShares,
  listSimilarInvestigations,
  pinPage,
  renameConversation,
  renamePin,
  reorderPins,
  searchConversations,
  searchInvestigations,
  testAssistantConnection,
  updateInvestigation,
  updatePage,
} from 'api/assistant';
import { useCallback } from 'react';
import type {
  AssistantPage,
  AssistantSettings,
  InvestigationsPage,
  SavedInvestigation,
  SearchConversationsParams,
  SearchInvestigationsParams,
  UsagePeriod,
} from 'types/assistant.types';

const ASSISTANT_SETTINGS_QUERY_KEY = ['assistant:settings'] as const;
const MY_USAGE_QUERY_KEY = ['assistant:myUsage'] as const;
const CONVERSATIONS_QUERY_KEY = ['assistant:conversations'] as const;
const PINS_QUERY_KEY = ['assistant:pins'] as const;
const INVESTIGATIONS_QUERY_KEY = ['assistant:investigations'] as const;
const INVESTIGATION_QUERY_KEY = ['assistant:investigation'] as const;
const PAGES_QUERY_KEY = ['assistant:pages'] as const;
const PAGE_QUERY_KEY = ['assistant:page'] as const;
const SHARES_QUERY_KEY = ['assistant:shares'] as const;
const SHARE_QUERY_KEY = ['assistant:share'] as const;

export const useAssistantSettings = (
  options?: Partial<UseQueryOptions<AssistantSettings>>
) =>
  useQuery({
    queryKey: ASSISTANT_SETTINGS_QUERY_KEY,
    queryFn: () => getAssistantSettings(),
    ...options,
  });

export const useChangeAssistantSettings = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: changeAssistantSettings,
    onSuccess: (settings) => {
      queryClient.setQueryData(ASSISTANT_SETTINGS_QUERY_KEY, settings);
      // It comes with the token limit.
      void queryClient.invalidateQueries({ queryKey: MY_USAGE_QUERY_KEY });
    },
  });
};

export const useTestAssistantConnection = () =>
  useMutation({ mutationFn: testAssistantConnection });

// What the user took today, read again each time that it is enabled.
export const useMyUsage = ({ enabled }: { enabled: boolean }) =>
  useQuery({
    queryKey: MY_USAGE_QUERY_KEY,
    queryFn: ({ signal }) => getMyUsage(signal),
    enabled,
    // The count of a tab that stayed open can be from the day before.
    refetchOnWindowFocus: true,
  });

// PMM Server counts an answer shortly after its end.
const USAGE_DELAY_MS = 500;

// Does nothing while no useMyUsage is enabled.
export const useRefreshMyUsage = () => {
  const queryClient = useQueryClient();

  return useCallback(() => {
    setTimeout(
      () =>
        void queryClient.invalidateQueries({ queryKey: MY_USAGE_QUERY_KEY }),
      USAGE_DELAY_MS
    );
  }, [queryClient]);
};

export const useUsage = (period: UsagePeriod) =>
  useQuery({
    queryKey: ['assistant:usage', period],
    queryFn: ({ signal }) => getUsage(period, signal),
  });

// The user's saved chats, the last updated first.
export const useConversations = (params: SearchConversationsParams = {}) =>
  useQuery({
    queryKey: [...CONVERSATIONS_QUERY_KEY, params],
    queryFn: ({ signal }) => searchConversations(params, signal),
    placeholderData: keepPreviousData,
  });

export const useRefreshConversations = () => {
  const queryClient = useQueryClient();

  return () =>
    queryClient.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY });
};

// One saved chat as it is on PMM Server now: a cached one could miss its last messages.
export const useSavedConversation = (conversationId?: string) =>
  useQuery({
    queryKey: ['assistant:conversation', conversationId],
    queryFn: conversationId
      ? ({ signal }) => getConversation(conversationId, signal)
      : skipToken,
    gcTime: 0,
    staleTime: Infinity,
  });

export const useRenameConversation = () => {
  const refresh = useRefreshConversations();

  return useMutation({ mutationFn: renameConversation, onSuccess: refresh });
};

export const useDeleteConversation = () => {
  const refresh = useRefreshConversations();

  return useMutation({ mutationFn: deleteConversation, onSuccess: refresh });
};

export const useDeleteAllConversations = () => {
  const refresh = useRefreshConversations();

  return useMutation({
    mutationFn: deleteAllConversations,
    onSuccess: refresh,
  });
};

export const usePins = () =>
  useQuery({
    queryKey: PINS_QUERY_KEY,
    queryFn: ({ signal }) => listPins(signal),
  });

// Reads the pins again after an error too, which can mean that they changed in another tab. A page knows its pin.
const usePinMutation = <TVariables>(
  mutationFn: (variables: TVariables) => Promise<void>
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn,
    onSettled: () =>
      Promise.all(
        [PINS_QUERY_KEY, PAGES_QUERY_KEY, PAGE_QUERY_KEY].map((queryKey) =>
          queryClient.invalidateQueries({ queryKey })
        )
      ),
  });
};

export const useCreatePin = () => usePinMutation(createPin);

export const usePinPage = () => usePinMutation(pinPage);

export const useRenamePin = () => usePinMutation(renamePin);

export const useReorderPins = () => usePinMutation(reorderPins);

export const useDeletePin = () => usePinMutation(deletePin);

// The investigations that the user can read, the last changed first.
export const useInvestigations = (
  params: SearchInvestigationsParams = {},
  options?: Partial<UseQueryOptions<InvestigationsPage>>
) =>
  useQuery({
    queryKey: [...INVESTIGATIONS_QUERY_KEY, params],
    queryFn: ({ signal }) => searchInvestigations(params, signal),
    placeholderData: keepPreviousData,
    ...options,
  });

export const useInvestigation = (
  investigationId: string,
  options?: Partial<UseQueryOptions<SavedInvestigation>>
) =>
  useQuery({
    queryKey: [...INVESTIGATION_QUERY_KEY, investigationId],
    queryFn: ({ signal }) => getInvestigation(investigationId, signal),
    ...options,
  });

// One investigation as it is on PMM Server when a change of it begins; it stays the same while the user edits.
export const useInvestigationToUpdate = (investigationId: string) =>
  useQuery({
    queryKey: ['assistant:investigation-to-update', investigationId],
    queryFn: ({ signal }) => getInvestigation(investigationId, signal),
    gcTime: 0,
    staleTime: Infinity,
  });

export const useSimilarInvestigations = (investigationId: string) =>
  useQuery({
    // Read again when any investigation changes.
    queryKey: [...INVESTIGATIONS_QUERY_KEY, 'similar', investigationId],
    queryFn: ({ signal }) => listSimilarInvestigations(investigationId, signal),
  });

const useRefreshInvestigations = () => {
  const queryClient = useQueryClient();

  return () =>
    queryClient.invalidateQueries({ queryKey: INVESTIGATIONS_QUERY_KEY });
};

export const useCreateInvestigation = () => {
  const refresh = useRefreshInvestigations();

  return useMutation({ mutationFn: createInvestigation, onSuccess: refresh });
};

export const useUpdateInvestigation = () => {
  const queryClient = useQueryClient();
  const refresh = useRefreshInvestigations();

  return useMutation({
    mutationFn: updateInvestigation,
    onSuccess: (_, { investigationId }) =>
      Promise.all([
        refresh(),
        queryClient.invalidateQueries({
          queryKey: [...INVESTIGATION_QUERY_KEY, investigationId],
        }),
      ]),
  });
};

export const useDeleteInvestigation = () => {
  const refresh = useRefreshInvestigations();

  return useMutation({ mutationFn: deleteInvestigation, onSuccess: refresh });
};

export const usePages = () =>
  useQuery({
    queryKey: PAGES_QUERY_KEY,
    queryFn: ({ signal }) => listPages(signal),
  });

export const usePage = (pageId: string) =>
  useQuery({
    queryKey: [...PAGE_QUERY_KEY, pageId],
    queryFn: ({ signal }) => getPage(pageId, signal),
  });

// Shows a page that PMM Server just returned, and reads the lists that name it again.
export const useStorePage = () => {
  const queryClient = useQueryClient();

  return (page: AssistantPage) => {
    queryClient.setQueryData([...PAGE_QUERY_KEY, page.pageId], page);
    void queryClient.invalidateQueries({ queryKey: PAGES_QUERY_KEY });
    void queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY });
  };
};

export const useCreatePage = () => {
  const storePage = useStorePage();

  return useMutation({ mutationFn: createPage, onSuccess: storePage });
};

export const useUpdatePage = () => {
  const queryClient = useQueryClient();
  const storePage = useStorePage();

  return useMutation({
    mutationFn: updatePage,
    onSuccess: storePage,
    // It can have changed in another tab.
    onError: (_, { pageId }) =>
      queryClient.invalidateQueries({ queryKey: [...PAGE_QUERY_KEY, pageId] }),
  });
};

export const useDeletePage = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: deletePage,
    onSuccess: (_, pageId) => {
      queryClient.removeQueries({ queryKey: [...PAGE_QUERY_KEY, pageId] });
      return Promise.all(
        [PINS_QUERY_KEY, PAGES_QUERY_KEY].map((queryKey) =>
          queryClient.invalidateQueries({ queryKey })
        )
      );
    },
  });
};

export const useShares = (pageId: string) =>
  useQuery({
    queryKey: [...SHARES_QUERY_KEY, pageId],
    queryFn: ({ signal }) => listShares(pageId, signal),
  });

export const useShare = (shareId: string) =>
  useQuery({
    queryKey: [...SHARE_QUERY_KEY, shareId],
    queryFn: ({ signal }) => getShare(shareId, signal),
  });

export const useCreateShare = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: createShare,
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: SHARES_QUERY_KEY }),
    // It can have changed in another tab.
    onError: (_, { pageId }) =>
      queryClient.invalidateQueries({ queryKey: [...PAGE_QUERY_KEY, pageId] }),
  });
};

export const useDeleteShare = () => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: deleteShare,
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: SHARES_QUERY_KEY }),
  });
};
