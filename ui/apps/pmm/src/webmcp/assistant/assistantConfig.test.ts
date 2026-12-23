import { afterEach, describe, expect, it } from 'vitest';
import {
  type AssistantConfig,
  DEFAULT_ASSISTANT_CONFIG,
  isAssistantConfigured,
  isValidBaseUrl,
  loadAssistantConfig,
  saveAssistantConfig,
} from './assistantConfig';

describe('assistantConfig', () => {
  afterEach(() => window.localStorage.clear());

  it('round-trips a saved config', () => {
    const config: AssistantConfig = {
      baseUrl: 'http://localhost:11434/v1',
      apiKey: 'k',
      model: 'qwen3',
      effort: 'high',
    };
    saveAssistantConfig(config);
    expect(loadAssistantConfig()).toEqual(config);
  });

  it('replaces unknown or missing values with the defaults', () => {
    window.localStorage.setItem(
      'pmm.assistant.config',
      JSON.stringify({ apiKey: 3, model: null, effort: 'max' })
    );
    expect(loadAssistantConfig()).toEqual(DEFAULT_ASSISTANT_CONFIG);
  });

  it('falls back to the defaults on unreadable storage', () => {
    window.localStorage.setItem('pmm.assistant.config', '{');
    expect(loadAssistantConfig()).toEqual(DEFAULT_ASSISTANT_CONFIG);
  });

  it('needs an http(s) base URL and a model, but no key', () => {
    expect(isValidBaseUrl('https://openrouter.ai/api/v1')).toBe(true);
    expect(isValidBaseUrl('ftp://host')).toBe(false);
    expect(isValidBaseUrl('openrouter.ai')).toBe(false);
    expect(isAssistantConfigured(DEFAULT_ASSISTANT_CONFIG)).toBe(false);
    expect(
      isAssistantConfigured({ ...DEFAULT_ASSISTANT_CONFIG, model: 'm' })
    ).toBe(true);
  });
});
