import { tz } from '@date-fns/tz';
import { differenceInCalendarDays } from 'date-fns';
import type { Conversation } from 'types/assistant.types';
import { Messages } from './history.messages';

export interface ConversationGroup {
  title: string;
  conversations: Conversation[];
}

const LAST_WEEK_DAYS = 7;

const groupTitle = (days: number) => {
  if (days <= 0) {
    return Messages.groups.today;
  }
  if (days === 1) {
    return Messages.groups.yesterday;
  }
  return days <= LAST_WEEK_DAYS
    ? Messages.groups.lastWeek
    : Messages.groups.older;
};

// Splits the conversations, the last updated first, by the user's calendar days.
export const groupConversations = (
  conversations: Conversation[],
  timezone: string,
  now: Date
): ConversationGroup[] => {
  const groups: ConversationGroup[] = [];
  for (const conversation of conversations) {
    const title = groupTitle(
      differenceInCalendarDays(now, conversation.updatedAt, {
        in: tz(timezone),
      })
    );
    const last = groups.at(-1);
    if (last?.title === title) {
      last.conversations.push(conversation);
    } else {
      groups.push({ title, conversations: [conversation] });
    }
  }
  return groups;
};
