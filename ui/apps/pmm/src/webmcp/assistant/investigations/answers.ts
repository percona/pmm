import type { ChatMessage } from '@mui/x-chat/headless';
import { answerData } from '../history/modelHistory';

export const isFinished = (message: ChatMessage) =>
  !!answerData(message).apiMessages?.length;

export const countAnswers = (messages: ChatMessage[]) =>
  messages.filter(isFinished).length;

// The messages up to the end of that many finished answers, and the newer ones.
export const splitAtAnswer = (messages: ChatMessage[], answers: number) => {
  const ends = messages.flatMap((message, i) =>
    isFinished(message) ? [i + 1] : []
  );
  const end = answers > 0 ? (ends[answers - 1] ?? messages.length) : 0;
  return [messages.slice(0, end), messages.slice(end)] as const;
};
