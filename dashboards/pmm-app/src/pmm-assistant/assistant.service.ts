import axios from 'axios';
import { AssistantResponse } from './assistant.types';

const NO_MODEL_STATUS = 501;

export const getSummary = async (): Promise<{ summary: string } | null> => {
  try {
    const { data } = await axios.get<{ summary: string }>('/v1/home/summary');

    return data;
  } catch (e) {
    if (axios.isAxiosError(e) && e.response?.status === NO_MODEL_STATUS) {
      return null;
    }

    throw e;
  }
};

export const askAssistant = async (prompt: string): Promise<AssistantResponse> => {
  const { data } = await axios.post<AssistantResponse>('/v1/home/assistant', { prompt });

  return data;
};

export const getDashboardVersion = async (uid: string): Promise<number> => {
  const { data } = await axios.get<{ dashboard: { version: number } }>(
    `/graph/api/dashboards/uid/${encodeURIComponent(uid)}`,
  );

  return data.dashboard.version;
};
