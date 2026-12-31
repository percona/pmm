import Typography from '@mui/material/Typography';
import {
  useChatActions,
  useChatStatus,
  useMessageIds,
} from '@mui/x-chat/headless';
import { type FC, useEffect } from 'react';
import { Messages } from './Assistant.messages';
import { useAssistant } from './assistantContext';
import type { QuestionData } from './history/modelHistory';

// Sends the questions asked outside the composer; one that comes during an answer waits for its end.
export const QuestionSender: FC = () => {
  const { question, clearQuestion, openChat, ask } = useAssistant();
  const { sendMessage } = useChatActions();
  const { isStreaming } = useChatStatus();
  const isEmpty = useMessageIds().length === 0;

  useEffect(() => {
    if (question?.newChat && !isEmpty) {
      openChat();
      ask(question.prompt, question);
      return;
    }
    if (!question || isStreaming) {
      return;
    }
    // The chat drops a message sent in the same task in which its last answer ended.
    const timer = setTimeout(() => {
      clearQuestion();
      void sendMessage({
        parts: [{ type: 'text', text: question.prompt }],
        metadata: {
          asPage: question.asPage,
          alertRuleUids: question.alertRuleUids,
        } satisfies QuestionData,
      });
    });
    return () => clearTimeout(timer);
  }, [
    question,
    isEmpty,
    isStreaming,
    openChat,
    ask,
    clearQuestion,
    sendMessage,
  ]);

  if (!question || !isStreaming) {
    return null;
  }
  return (
    <Typography
      variant="caption"
      color="text.secondary"
      noWrap
      title={question.prompt}
      sx={{ px: 2, pb: 1 }}
    >
      {Messages.askedNext(question.prompt)}
    </Typography>
  );
};
