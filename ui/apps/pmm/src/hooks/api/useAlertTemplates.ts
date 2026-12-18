import {
  useMutation,
  UseMutationOptions,
  useQuery,
  useQueryClient,
  UseQueryOptions,
} from '@tanstack/react-query';
import {
  createRuleFromTemplate,
  createTemplate,
  deleteTemplate,
  listTemplates,
  updateTemplate,
} from 'api/alert-templates';
import {
  CreateRulePayload,
  CreateTemplatePayload,
  CreateTemplateResponse,
  Template,
  DeleteTemplatePayload,
  ListTemplatesParams,
  ListTemplatesResponse,
  UpdateTemplatePayload,
  UpdateTemplateResponse,
} from 'types/alert-templates.types';
import { EmptyResponse } from 'types/util.types';
import { useDebouncedValue } from 'hooks/utils/useDebouncedValue';

const KEYS = {
  LIST_TEMPLATES: 'alert-templates:list',
  CREATE_TEMPLATE: 'alert-templates:create',
  UPDATE_TEMPLATE: 'alert-templates:update',
  DELETE_TEMPLATE: 'alert-templates:delete',
  CREATE_RULE: 'alert-templates:create-rule',
  DRY_RUN: 'alert-templates:dry-run',
};

export const useAlertTemplates = (
  params?: ListTemplatesParams,
  options?: Partial<UseQueryOptions<ListTemplatesResponse>>
) =>
  useQuery({
    queryKey: [KEYS.LIST_TEMPLATES, params],
    queryFn: () => listTemplates(params),
    ...options,
  });

export const useCreateTemplate = (
  options?: Partial<
    UseMutationOptions<CreateTemplateResponse, Error, CreateTemplatePayload>
  >
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationKey: [KEYS.CREATE_TEMPLATE],
    mutationFn: (payload) => createTemplate(payload),
    ...options,
    onSuccess: async (data, variables, onMutate, context) => {
      await options?.onSuccess?.(data, variables, onMutate, context);
      await queryClient.invalidateQueries({
        queryKey: [KEYS.LIST_TEMPLATES],
      });
    },
  });
};

export const useUpdateTemplate = (
  options?: Partial<
    UseMutationOptions<UpdateTemplateResponse, Error, UpdateTemplatePayload>
  >
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationKey: [KEYS.UPDATE_TEMPLATE],
    mutationFn: (payload) => updateTemplate(payload),
    ...options,
    onSuccess: async (data, variables, onMutate, context) => {
      await options?.onSuccess?.(data, variables, onMutate, context);
      await queryClient.invalidateQueries({
        queryKey: [KEYS.LIST_TEMPLATES],
      });
    },
  });
};

export const useDeleteTemplate = (
  options?: Partial<
    UseMutationOptions<EmptyResponse, Error, DeleteTemplatePayload>
  >
) => {
  const queryClient = useQueryClient();

  return useMutation({
    mutationKey: [KEYS.DELETE_TEMPLATE],
    mutationFn: deleteTemplate,
    ...options,
    onSuccess: async (data, variables, onMutate, context) => {
      await options?.onSuccess?.(data, variables, onMutate, context);
      await queryClient.invalidateQueries({
        queryKey: [KEYS.LIST_TEMPLATES],
      });
    },
  });
};

export const useCreateRuleFromTemplate = (
  options?: Partial<UseMutationOptions<EmptyResponse, Error, CreateRulePayload>>
) =>
  useMutation({
    mutationKey: [KEYS.CREATE_RULE],
    mutationFn: createRuleFromTemplate,
    ...options,
  });

const DRY_RUN_DELAY_MS = 400;

interface TemplateDryRunParams {
  yaml: string;
  // Set when editing: the template is checked as an update of this one.
  name?: string;
  // False skips the check, e.g. while the YAML doesn't parse.
  enabled?: boolean;
}

// Checks the YAML on the server once typing pauses; a newer YAML cancels the call
// for the older one. `data` holds the templates the server would store.
export const useTemplateDryRun = ({
  yaml,
  name,
  enabled = true,
}: TemplateDryRunParams) => {
  const debouncedYaml = useDebouncedValue(yaml, DRY_RUN_DELAY_MS);

  const query = useQuery<Template[], Error>({
    queryKey: [KEYS.DRY_RUN, name, debouncedYaml],
    queryFn: async ({ signal }) =>
      name
        ? [
            (
              await updateTemplate(
                { name, yaml: debouncedYaml, dryRun: true },
                signal
              )
            ).template,
          ]
        : (await createTemplate({ yaml: debouncedYaml, dryRun: true }, signal))
            .templates,
    enabled: enabled && debouncedYaml.trim() !== '',
    retry: false,
    gcTime: 0,
  });

  return {
    ...query,
    // True while the user is typing or the check runs, so the result may be stale.
    isChecking: enabled && (yaml !== debouncedYaml || query.isFetching),
  };
};
