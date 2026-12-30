import Typography from '@mui/material/Typography';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import type { FC } from 'react';
import { useAssistant } from '../assistantContext';
import { ProblemList } from '../problems/ProblemList';
import { Messages as ProblemMessages } from '../problems/problems.messages';
import type { BlockProps } from './blocks.types';

export const ProblemsBlock: FC<BlockProps<'problems'>> = ({
  snapshot,
  expanded = false,
}) => {
  const messageTabIndex = useMessageContentTabIndex();
  const { askInNewChat } = useAssistant();
  const { problems, total, skipped } = snapshot.data;

  return (
    <>
      <ProblemList
        problems={problems}
        skipped={skipped}
        // The enlarged view covers the chat that would answer.
        onAsk={expanded ? undefined : askInNewChat}
        tabIndex={expanded ? undefined : messageTabIndex}
      />
      {total > problems.length && (
        <Typography variant="caption" color="text.secondary" component="p">
          {ProblemMessages.listed(problems.length, total)}
        </Typography>
      )}
    </>
  );
};
