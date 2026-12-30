import StopCircleOutlined from '@mui/icons-material/StopCircleOutlined';
import IconButton from '@mui/material/IconButton';
import Tooltip from '@mui/material/Tooltip';
import {
  ChatComposerSendButton,
  type ChatComposerSendButtonProps,
} from '@mui/x-chat';
import { useChatActions, useChatStatus } from '@mui/x-chat/headless';
import type { FC, MouseEvent } from 'react';
import { Messages } from './Assistant.messages';

// The chat keeps a disabled send button during an answer, and has none to stop it.
export const SendOrStopButton: FC<ChatComposerSendButtonProps> = (props) => {
  const { isStreaming } = useChatStatus();
  const { stopStreaming } = useChatActions();

  if (!isStreaming) {
    return <ChatComposerSendButton {...props} />;
  }
  const handleStop = ({ currentTarget }: MouseEvent<HTMLButtonElement>) => {
    // This button goes away, and the focus with it.
    currentTarget.closest('form')?.querySelector('textarea')?.focus();
    stopStreaming();
  };
  return (
    <Tooltip title={Messages.stop}>
      <IconButton
        aria-label={Messages.stop}
        color="primary"
        onClick={handleStop}
        sx={{ ml: 'auto', width: 36, height: 36 }}
      >
        <StopCircleOutlined />
      </IconButton>
    </Tooltip>
  );
};
