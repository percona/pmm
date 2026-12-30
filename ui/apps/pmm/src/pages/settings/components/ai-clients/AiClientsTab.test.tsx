import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import * as serviceAccountsApi from 'api/serviceAccounts';
import * as settingsApi from 'api/settings';
import { SETTINGS_MOCK } from 'api/__mocks__/settings';
import type { Settings } from 'types/settings.types';
import { TestWrapper } from 'utils/testWrapper';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { AiClientsTab } from './AiClientsTab';

vi.mock('./AssistantSection', () => ({
  AssistantSection: () => <div data-testid="assistant-section" />,
}));
vi.mock('api/settings');
vi.mock('api/serviceAccounts');

const updateSettingsMock = vi.mocked(settingsApi.updateSettings);
const createServiceAccountMock = vi.mocked(
  serviceAccountsApi.createServiceAccount
);
const createTokenMock = vi.mocked(serviceAccountsApi.createServiceAccountToken);

const renderTab = (settings: Partial<Settings>) =>
  render(
    <TestWrapper>
      {wrapWithQueryProvider(
        <AiClientsTab
          settings={{
            ...SETTINGS_MOCK,
            pmmPublicAddress: 'pmm.example.com',
            ...settings,
          }}
        />
      )}
    </TestWrapper>
  );

describe('AiClientsTab', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('shows only the switch while the endpoint is off', () => {
    renderTab({ mcpEnabled: false });

    expect(screen.getByTestId('mcp-off-hint')).toBeInTheDocument();
    expect(screen.queryByTestId('mcp-endpoint')).not.toBeInTheDocument();
    expect(screen.getByTestId('assistant-section')).toBeInTheDocument();
  });

  it('turns the endpoint on through the settings API', async () => {
    updateSettingsMock.mockResolvedValue({
      ...SETTINGS_MOCK,
      mcpEnabled: true,
    });
    renderTab({ mcpEnabled: false });

    fireEvent.click(
      screen.getByRole('switch', { name: 'Let AI clients read PMM' })
    );

    await waitFor(() =>
      expect(updateSettingsMock).toHaveBeenCalledWith({ enableMcp: true })
    );
  });

  it('shows the endpoint and creates a Viewer token with access control off', async () => {
    createServiceAccountMock.mockResolvedValue({
      id: 7,
      name: 'x',
      login: 'x',
      role: 'Viewer',
    });
    createTokenMock.mockResolvedValue({ id: 1, name: 'x', key: 'glsa_secret' });
    renderTab({ mcpEnabled: true, enableAccessControl: false });

    expect(screen.getByTestId('mcp-endpoint')).toHaveTextContent(
      'https://pmm.example.com/mcp'
    );
    expect(screen.getByTestId('mcp-snippet-claudeCode')).toHaveTextContent(
      'Bearer <token>'
    );

    fireEvent.click(screen.getByTestId('mcp-create-token'));

    expect(await screen.findByTestId('mcp-token')).toHaveTextContent(
      'glsa_secret'
    );
    expect(createServiceAccountMock).toHaveBeenCalledWith(
      expect.stringMatching(/^mcp-client-\d{14}$/),
      'Viewer'
    );
    expect(createTokenMock).toHaveBeenCalledWith(
      7,
      expect.stringMatching(/^mcp-client-/),
      90 * 24 * 60 * 60
    );
    expect(screen.getByTestId('mcp-snippet-claudeCode')).toHaveTextContent(
      'Bearer glsa_secret'
    );
  });

  it('points to user credentials instead of a token with access control on', () => {
    renderTab({ mcpEnabled: true, enableAccessControl: true });

    expect(screen.getByTestId('mcp-access-control-note')).toBeInTheDocument();
    expect(screen.queryByTestId('mcp-create-token')).not.toBeInTheDocument();
    expect(screen.getByTestId('mcp-snippet-claudeCode')).toHaveTextContent(
      'Basic <base64 of user:password>'
    );
  });

  it('switches between client snippets', () => {
    renderTab({ mcpEnabled: true, enableAccessControl: false });

    fireEvent.click(screen.getByRole('tab', { name: 'Cursor' }));

    expect(screen.getByTestId('mcp-snippet-cursor')).toHaveTextContent(
      '"mcpServers"'
    );
  });
});
