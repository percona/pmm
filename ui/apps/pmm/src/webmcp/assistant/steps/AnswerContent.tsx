import Box from '@mui/material/Box';
import { ChatMessageContent, type ChatMessageContentProps } from '@mui/x-chat';
import { useMessageContext } from '@mui/x-chat/headless';
import { type FC, useMemo } from 'react';
import { SaveInvestigation } from '../investigations/SaveInvestigation';
import { ItemBoundary } from '../ItemBoundary';
import { OpenAsPage } from '../pages/OpenAsPage';
import { AnswerTokens } from '../usage/AnswerTokens';
import { LiveSteps } from './LiveSteps';
import { Sources } from './Sources';
import { sourcesFromParts } from './steps';
import { useToolTitles } from './useToolTitles';

export const STEPS_CLASS = 'pmm-assistant-steps';

const Steps: FC = () => {
  const { message, streaming } = useMessageContext();
  const titles = useToolTitles();
  const steps = useMemo(
    () => sourcesFromParts(message?.parts ?? [], { streaming, titles }),
    [message?.parts, streaming, titles]
  );

  if (steps.length === 0) {
    return null;
  }
  return (
    <Box
      className={STEPS_CLASS}
      // The chat is a live region: StepsStatus announces the steps, and opening a disclosure announces nothing.
      aria-live="off"
      sx={{
        mt: 1,
        // The bubble spaces the text of Markdown lists.
        '&& :is(p, ul, ol, li)': { m: 0, p: 0, listStyle: 'none' },
      }}
    >
      {streaming ? <LiveSteps steps={steps} /> : <Sources steps={steps} />}
    </Box>
  );
};

// The content of a message, followed by the steps that made it and what they took.
export const AnswerContent: FC<ChatMessageContentProps> = ({
  afterContent,
  ...props
}) => (
  <ChatMessageContent
    {...props}
    afterContent={
      <>
        <ItemBoundary>
          <Steps />
        </ItemBoundary>
        <ItemBoundary>
          <AnswerTokens />
        </ItemBoundary>
        <ItemBoundary>
          <OpenAsPage />
        </ItemBoundary>
        <ItemBoundary>
          <SaveInvestigation />
        </ItemBoundary>
        {afterContent}
      </>
    }
  />
);
