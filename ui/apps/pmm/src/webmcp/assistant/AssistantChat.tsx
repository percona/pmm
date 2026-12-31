import { ChatBox } from '@mui/x-chat';
import type { ChatOnFinish } from '@mui/x-chat/headless';
import { useRefreshMyUsage } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { type FC, useCallback, useMemo } from 'react';
import type { SavedConversation } from 'types/assistant.types';
import { AskAboutThis } from './AskAboutThis';
import { Messages } from './Assistant.messages';
import { BLOCK_CLASS } from './blocks/BlockCard';
import { formatTime } from './blocks/blocks.utils';
import { createShowBlockTool } from './blocks/showBlockTool';
import {
  createChatCompletionsAdapter,
  type PanelTool,
} from './chatCompletionsAdapter';
import { EmptyChat } from './EmptyChat';
import { createGuideTool } from './guides/guideTool';
import { SaveStatus } from './history/SaveStatus';
import { useChatSaver } from './history/useChatSaver';
import { createFindInvestigationsTool } from './investigations/findInvestigationsTool';
import type { PageTool } from './pages/pageTools';
import { usePageTools } from './pages/usePageTools';
import { partRenderers } from './partRenderers';
import { QuestionSender } from './QuestionSender';
import { SendOrStopButton } from './SendOrStopButton';
import { AnswerContent, STEPS_CLASS } from './steps/AnswerContent';
import { StepsStatus } from './steps/StepsStatus';
import { UsageNotice } from './usage/UsageNotice';
import { useStickToBottom } from './useStickToBottom';

const toPanelTool = ({ execute, ...tool }: PageTool): PanelTool => ({
  ...tool,
  execute: async (input, options) => {
    const output = await execute(input, options);
    return { output, forModel: JSON.stringify(output) };
  },
});

const AboveComposer: FC = () => (
  <>
    <UsageNotice />
    <AskAboutThis />
  </>
);

// A new chat, or a saved or unsaved one to go on with.
export const AssistantChat: FC<{ saved?: SavedConversation }> = ({ saved }) => {
  const { initialMessages, onFinish, saveError, save, getConversationId } =
    useChatSaver(saved);
  const pageTools = usePageTools(getConversationId);
  const timezone = useTimezone();
  const adapter = useMemo(
    () =>
      createChatCompletionsAdapter({
        timezone,
        createPanelTools: () => [
          createShowBlockTool(),
          createGuideTool(),
          createFindInvestigationsTool(),
          ...pageTools.map(toPanelTool),
        ],
      }),
    [pageTools, timezone]
  );
  const localeText = useMemo(
    () => ({
      messageTimestampLabel: (time: string) =>
        formatTime(time, timezone, new Date()),
    }),
    [timezone]
  );
  const { scrollerRef, contentRef } = useStickToBottom();
  const refreshMyUsage = useRefreshMyUsage();
  const handleFinish = useCallback<ChatOnFinish>(
    (payload) => {
      void onFinish(payload);
      refreshMyUsage();
    },
    [onFinish, refreshMyUsage]
  );

  return (
    <ChatBox
      adapter={adapter}
      partRenderers={partRenderers}
      initialConversations={[{ id: 'pmm-assistant', title: Messages.title }]}
      initialActiveConversationId="pmm-assistant"
      initialMessages={initialMessages}
      onFinish={handleFinish}
      // Only makes room for the slot of that name, above the composer.
      suggestions={[Messages.title]}
      slotProps={{
        messageList: {
          slots: { messageListStatus: StepsStatus },
          slotProps: {
            messageListScroller: { ref: scrollerRef },
            messageListContent: { ref: contentRef },
          },
        },
      }}
      localeText={localeText}
      roleDisplayNames={{ user: Messages.you, assistant: Messages.title }}
      // Neither side has a picture, and the avatar column takes a fifth of the panel.
      slots={{
        messageAvatar: null,
        messageContent: AnswerContent,
        composerSendButton: SendOrStopButton,
        emptyState: EmptyChat,
        suggestions: AboveComposer,
      }}
      features={{
        attachments: false,
        conversationHeader: false,
        helperText: false,
        streamingIndicator: true,
      }}
      sx={{
        flex: 1,
        minHeight: 0,
        // The bubble is as wide as its text, too narrow for a chart or the steps.
        [`& .MuiChatMessage-bubble:has(.${BLOCK_CLASS}, .${STEPS_CLASS})`]: {
          width: '100%',
        },
        // Room for "Sending" and the time next to a short message.
        '& .MuiChatMessage-inlineMetaSpacer': { width: 116 },
        // ChatBox moves a reader who scrolled up along with an answer that grows. A row without
        // a box of its own turns that off, and useStickToBottom does the following.
        '& [data-message-list-row]': { display: 'contents' },
      }}
    >
      <SaveStatus error={saveError} onRetry={save} />
      <QuestionSender />
    </ChatBox>
  );
};
