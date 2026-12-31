import type { InternalAxiosRequestConfig } from 'axios';
import { api } from './api';
import { testMasking, updateOtelSettings } from './otel';
import { getSettings } from './settings';

const PATTERN = String.raw`^EMP_ID-[0-9]{6} \w+$`;

// The converter renames keys on the way in and out, so this test looks at the bodies behind it.
describe('OTEL API wire format', () => {
  const originalAdapter = api.defaults.adapter;

  const stubApi = (body: unknown) => {
    const calls: InternalAxiosRequestConfig[] = [];
    api.defaults.adapter = async (config) => {
      calls.push(config);
      return {
        data: JSON.stringify(body),
        status: 200,
        statusText: 'OK',
        headers: {},
        config,
      };
    };
    return calls;
  };

  const sentBody = (config: InternalAxiosRequestConfig) =>
    JSON.parse(config.data as string);

  afterEach(() => {
    api.defaults.adapter = originalAdapter;
  });

  it('reads the stored rules from the settings', async () => {
    stubApi({
      settings: {
        otel: {
          collector_enabled: true,
          mask_names: ['badge_no'],
          mask_patterns: [PATTERN],
        },
      },
    });

    expect((await getSettings()).otel).toEqual({
      collectorEnabled: true,
      maskNames: ['badge_no'],
      maskPatterns: [PATTERN],
    });
  });

  it('tests rules on a text', async () => {
    const calls = stubApi({ text: 'mask_names [REDACTED]' });

    const res = await testMasking({
      text: 'mask_names EMP',
      maskNames: { values: ['badge_no'] },
      maskPatterns: { values: [PATTERN] },
    });

    expect(res).toEqual({ text: 'mask_names [REDACTED]' });
    expect(calls).toHaveLength(1);
    expect(calls[0].method).toBe('post');
    expect(calls[0].url).toBe('/otel:testMasking');
    expect(calls[0].disableNotifications).toBe(true);
    expect(sentBody(calls[0])).toEqual({
      text: 'mask_names EMP',
      mask_names: { values: ['badge_no'] },
      mask_patterns: { values: [PATTERN] },
    });
  });

  it('sends only the given settings, and an empty list as one', async () => {
    const calls = stubApi({ settings: { otel: { mask_patterns: [] } } });

    const settings = await updateOtelSettings({ maskPatterns: { values: [] } });

    expect(settings.otel?.maskPatterns).toEqual([]);
    expect(calls[0].method).toBe('put');
    expect(calls[0].url).toBe('/server/settings');
    expect(calls[0].disableNotifications).toBe(true);
    expect(sentBody(calls[0])).toEqual({
      otel: { mask_patterns: { values: [] } },
    });
  });
});
