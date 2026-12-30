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
  createPin,
  deleteAllConversations,
  deleteConversation,
  deleteInvestigation,
  deletePin,
  getAssistantSettings,
  getConversation,
  getInvestigation,
  listPins,
  renameConversation,
  renamePin,
  reorderPins,
  searchConversations,
  searchInvestigations,
  testAssistantConnection,
  updateInvestigation,
} from 'api/assistant';
import type {
  AssistantSettings,
  InvestigationsPage,
  SearchConversationsParams,
  SearchInvestigationsParams,
} from 'types/assistant.types';

const ASSISTANT_SETTINGS_QUERY_KEY = ['assistant:settings'] as const;
const CONVERSATIONS_QUERY_KEY = ['assistant:conversations'] as const;
const PINS_QUERY_KEY = ['assistant:pins'] as const;
const INVESTIGATIONS_QUERY_KEY = ['assistant:investigations'] as const;
const INVESTIGATION_QUERY_KEY = ['assistant:investigation'] as const;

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
    onSuccess: (settings) =>
      queryClient.setQueryData(ASSISTANT_SETTINGS_QUERY_KEY, settings),
  });
};

export const useTestAssistantConnection = () =>
  useMutation({ mutationFn: testAssistantConnection });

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

// Reads the pins again after an error too, which can mean that they changed in another tab.
const usePinMutation = <TVariables>(
  mutationFn: (variables: TVariables) => Promise<void>
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn,
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: PINS_QUERY_KEY }),
  });
};

export const useCreatePin = () => usePinMutation(createPin);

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

export const useInvestigation = (investigationId: string) =>
  useQuery({
    queryKey: [...INVESTIGATION_QUERY_KEY, investigationId],
    queryFn: ({ signal }) => getInvestigation(investigationId, signal),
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
