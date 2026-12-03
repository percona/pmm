import type { GenericAbortSignal } from 'axios';
import {
  CreateRulePayload,
  CreateTemplatePayload,
  CreateTemplateResponse,
  DeleteTemplatePayload,
  ListTemplatesParams,
  ListTemplatesResponse,
  UpdateTemplatePayload,
  UpdateTemplateResponse,
} from 'types/alert-templates.types';
import { EmptyResponse } from 'types/util.types';
import { api } from './api';

export const listTemplates = async (
  params?: ListTemplatesParams
): Promise<ListTemplatesResponse> => {
  const res = await api.get<ListTemplatesResponse>('/alerting/templates', {
    params,
  });
  return res.data;
};

// Template editor calls: the editor shows the server's error itself, so no global toast.
export const createTemplate = async (
  payload: CreateTemplatePayload,
  signal?: GenericAbortSignal
): Promise<CreateTemplateResponse> => {
  const res = await api.post<CreateTemplateResponse>(
    '/alerting/templates',
    payload,
    { disableNotifications: true, signal }
  );
  return res.data;
};

export const updateTemplate = async (
  { name, yaml, dryRun }: UpdateTemplatePayload,
  signal?: GenericAbortSignal
): Promise<UpdateTemplateResponse> => {
  const res = await api.put<UpdateTemplateResponse>(
    `/alerting/templates/${encodeURIComponent(name)}`,
    { name, yaml, dryRun },
    { disableNotifications: true, signal }
  );
  return res.data;
};

export const deleteTemplate = async ({
  name,
}: DeleteTemplatePayload): Promise<EmptyResponse> => {
  const res = await api.delete<EmptyResponse>(
    `/alerting/templates/${encodeURIComponent(name)}`
  );
  return res.data;
};

export const createRuleFromTemplate = async (
  payload: CreateRulePayload
): Promise<EmptyResponse> => {
  const res = await api.post<EmptyResponse>('/alerting/rules', payload);
  return res.data;
};
