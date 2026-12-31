import { fireEvent, render, screen } from '@testing-library/react';
import * as assistantApi from 'api/assistant';
import { AuthContext } from 'contexts/auth';
import { UserContext } from 'contexts/user';
import { MemoryRouter } from 'react-router-dom';
import type { AssistantSettings } from 'types/assistant.types';
import type { User } from 'types/user.types';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Assistant } from './Assistant';
import { AssistantProvider } from './assistantContext';

vi.mock('api/assistant');
vi.mock('@mui/x-chat', () => ({ ChatBox: () => <div data-testid="chat" /> }));

const mcp = vi.hoisted(() => ({ enabled: true }));
vi.mock('hooks/api/useSettings', () => ({
  useReadonlySettings: () => ({ data: { mcpEnabled: mcp.enabled } }),
}));

const getSettingsMock = vi.mocked(assistantApi.getAssistantSettings);

const settings: AssistantSettings = {
  enabled: true,
  baseUrl: '',
  model: 'vendor/model',
  reasoningEffort: '',
  ticketUrlTemplate: '',
  dailyTokenLimit: 0,
  enforceDailyTokenLimit: false,
  apiKeySet: false,
};

const renderAssistant = (user: Partial<User> = {}) =>
  render(
    <MemoryRouter>
      <AuthContext.Provider
        value={{ isLoading: false, isLoggedIn: true, isAnonymous: false }}
      >
        <UserContext.Provider value={{ isLoading: false, user: user as User }}>
          {wrapWithQueryProvider(
            <AssistantProvider>
              <Assistant />
            </AssistantProvider>
          )}
        </UserContext.Provider>
      </AuthContext.Provider>
    </MemoryRouter>
  );

describe('Assistant', () => {
  beforeEach(() => {
    mcp.enabled = true;
    getSettingsMock.mockReset().mockResolvedValue(settings);
    vi.stubGlobal('isSecureContext', true);
  });

  afterEach(() => vi.unstubAllGlobals());

  it('opens a panel that names the model', async () => {
    renderAssistant();

    fireEvent.click(await screen.findByTestId('pmm-assistant-open'));

    expect(screen.getByTestId('pmm-assistant')).toHaveTextContent(
      'vendor/model'
    );
    // A long model name must not wrap the header.
    expect(screen.getByTitle('vendor/model')).toHaveClass(
      'MuiTypography-noWrap'
    );
    expect(screen.getByTestId('chat')).toBeInTheDocument();
    expect(
      screen.queryByRole('link', { name: 'Assistant settings' })
    ).not.toBeInTheDocument();
  });

  it('links administrators to the settings', async () => {
    renderAssistant({ isPMMAdmin: true });

    fireEvent.click(await screen.findByTestId('pmm-assistant-open'));

    expect(
      screen.getByRole('link', { name: 'Assistant settings' })
    ).toHaveAttribute('href', '/settings/ai-clients#pmm-assistant');
  });

  it('is hidden while an administrator has not turned it on', async () => {
    getSettingsMock.mockResolvedValue({ ...settings, enabled: false });
    renderAssistant();

    await vi.waitFor(() =>
      expect(getSettingsMock.mock.settledResults[0]?.type).toBe('fulfilled')
    );
    expect(screen.queryByTestId('pmm-assistant-open')).not.toBeInTheDocument();
  });

  it.each([
    ['the MCP endpoint is off', () => (mcp.enabled = false)],
    ['PMM is open over HTTP', () => vi.stubGlobal('isSecureContext', false)],
  ])('is hidden and asks for no settings when %s', (_name, arrange) => {
    arrange();
    renderAssistant();

    expect(screen.queryByTestId('pmm-assistant-open')).not.toBeInTheDocument();
    expect(getSettingsMock).not.toHaveBeenCalled();
  });
});
