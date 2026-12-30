import { fireEvent, render, screen } from '@testing-library/react';
import { getAssistantSettings } from 'api/assistant';
import { useAssistantSettings } from 'hooks/api/useAssistant';
import type { User } from 'types/user.types';
import { TEST_USER_ADMIN, TEST_USER_VIEWER } from 'utils/testStubs';
import { wrapWithQueryProvider } from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AskBox } from './AskBox';

const assistant = vi.hoisted(() => ({
  available: true as boolean | undefined,
  askInNewChat: vi.fn(),
}));
vi.mock('api/assistant');
vi.mock('webmcp/assistant/useAssistantAvailable', () => ({
  useAssistantAvailable: () => assistant.available,
}));
vi.mock('webmcp/assistant/assistantContext', () => ({
  useAssistant: () => ({ askInNewChat: assistant.askInNewChat }),
}));

// Elsewhere in PMM, the menu and the panel read the settings.
const SettingsReader = () => {
  useAssistantSettings();
  return null;
};

const renderBox = (user: User = TEST_USER_ADMIN) =>
  render(
    <TestWrapper userContext={{ isLoading: false, user }}>
      {wrapWithQueryProvider(
        <>
          <SettingsReader />
          <AskBox />
        </>
      )}
    </TestWrapper>
  );
const question = () => screen.getByRole('textbox', { name: 'Ask a question' });
const asPage = () => screen.getByRole('switch', { name: 'Answer as a page' });

beforeEach(() => {
  localStorage.clear();
  assistant.available = true;
  assistant.askInNewChat.mockReset();
  vi.mocked(getAssistantSettings)
    .mockReset()
    .mockResolvedValue({ enabled: true } as never);
  vi.stubGlobal('isSecureContext', true);
});
afterEach(() => vi.unstubAllGlobals());

describe('AskBox', () => {
  it('asks for a page by default', () => {
    renderBox();
    const button = screen.getByRole('button', { name: 'Ask' });
    expect(button).toBeDisabled();

    fireEvent.change(question(), { target: { value: ' Why is db1 slow? ' } });
    fireEvent.click(button);

    expect(assistant.askInNewChat.mock.calls).toEqual([
      ['Why is db1 slow?', { asPage: true }],
    ]);
    expect(question()).toHaveValue('');
  });

  it('remembers when the user wants no page', () => {
    const { unmount } = renderBox();
    fireEvent.click(asPage());
    unmount();
    renderBox();

    expect(asPage()).not.toBeChecked();
    fireEvent.click(
      screen.getByRole('button', { name: 'What changed in the last hour?' })
    );

    expect(assistant.askInNewChat.mock.calls).toEqual([
      ['What changed in the last hour?', { asPage: false }],
    ]);
  });

  it('claims nothing until PMM Server has answered', () => {
    assistant.available = undefined;
    renderBox();

    expect(screen.getByRole('status')).toHaveAccessibleName(
      'Checking whether PMM Assistant is available'
    );
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  describe('without the assistant', () => {
    beforeEach(() => {
      assistant.available = false;
    });

    it('sends an administrator to the settings', () => {
      const { container } = renderBox();

      expect(container).toHaveTextContent(
        /^To ask PMM Assistant a question, set it up in Settings > AI clients\.$/
      );
      expect(
        screen.getByRole('link', { name: 'Settings > AI clients' })
      ).toHaveAttribute('href', '/settings/ai-clients#pmm-assistant');
    });

    it('sends others to an administrator', () => {
      const { container } = renderBox(TEST_USER_VIEWER);

      expect(container).toHaveTextContent(
        /^To ask PMM Assistant a question, ask a PMM administrator to set it up\.$/
      );
      expect(screen.queryByRole('link')).not.toBeInTheDocument();
    });

    it('names HTTPS when that is what is missing', () => {
      vi.stubGlobal('isSecureContext', false);
      const { container } = renderBox();

      expect(container).toHaveTextContent(
        /^To ask PMM Assistant a question, open PMM over HTTPS with a certificate that your browser trusts\.$/
      );
    });

    it('does not take a failed request for an assistant that is off', async () => {
      vi.mocked(getAssistantSettings).mockRejectedValueOnce(
        new Error('failed')
      );
      renderBox();

      expect(
        await screen.findByText(
          'PMM could not check whether PMM Assistant is available.'
        )
      ).toBeInTheDocument();
      fireEvent.click(screen.getByRole('button', { name: 'Try again' }));

      expect(
        await screen.findByRole('link', { name: 'Settings > AI clients' })
      ).toBeInTheDocument();
      expect(getAssistantSettings).toHaveBeenCalledTimes(2);
    });
  });
});
