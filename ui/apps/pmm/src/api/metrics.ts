import { isAxiosError } from 'axios';
import { Sample, Series, TimeWindow } from 'types/home.types';
import { grafanaApi } from './api';

const DATASOURCE_NAME = 'Metrics';

interface PromResult {
  metric: Record<string, string>;
  values?: [number, string][];
  value?: [number, string];
}

interface PromResponse {
  status: string;
  error?: string;
  data: { resultType: string; result: PromResult[] };
}

interface FrontendSettings {
  datasources?: Record<string, { uid?: string }>;
}

export const getMetricsDatasourceUid = async (): Promise<string> => {
  try {
    const res = await grafanaApi.get<{ uid: string }>(
      `datasources/name/${DATASOURCE_NAME}`,
      { disableNotifications: true }
    );
    return res.data.uid;
  } catch (err) {
    if (!isAxiosError(err) || err.response?.status !== 403) {
      throw err;
    }
  }

  // Viewers may not read datasources by name; the frontend settings list them.
  const res = await grafanaApi.get<FrontendSettings>('frontend/settings', {
    disableNotifications: true,
  });
  const uid = res.data.datasources?.[DATASOURCE_NAME]?.uid;
  if (!uid) {
    throw new Error(`Datasource '${DATASOURCE_NAME}' not found`);
  }
  return uid;
};

const toSeconds = (d: Date) => d.getTime() / 1000;

export const queryRange = async (
  uid: string,
  expr: string,
  w: TimeWindow,
  stepSeconds: number
): Promise<Series[]> => {
  const res = await grafanaApi.get<PromResponse>(
    `datasources/proxy/uid/${uid}/api/v1/query_range`,
    {
      params: {
        query: expr,
        start: toSeconds(w.from),
        end: toSeconds(w.to),
        step: stepSeconds,
      },
      disableNotifications: true,
    }
  );
  return (res.data.data.result ?? []).map((r) => ({
    labels: r.metric,
    points: (r.values ?? []).map(([t, v]) => ({
      time: new Date(t * 1000),
      value: Number(v),
    })),
  }));
};

export const queryInstant = async (
  uid: string,
  expr: string,
  at: Date
): Promise<Sample[]> => {
  const res = await grafanaApi.get<PromResponse>(
    `datasources/proxy/uid/${uid}/api/v1/query`,
    {
      params: { query: expr, time: toSeconds(at) },
      disableNotifications: true,
    }
  );
  return (res.data.data.result ?? []).flatMap((r) =>
    r.value ? [{ labels: r.metric, value: Number(r.value[1]) }] : []
  );
};
