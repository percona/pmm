import type { Investigation } from 'types/assistant.types';
import { Messages } from './InvestigationPage.messages';

const MAX_SUMMARY = 2000;

// Another user can have written the text: on one line and inside quotes, it reads as the quote that it is.
const quoted = (text: string) => text.replace(/["\s]+/g, ' ').trim();

// The question that starts a new chat about an investigation.
export const askPrompt = ({
  title,
  summary,
}: Pick<Investigation, 'title' | 'summary'>) =>
  Messages.askPrompt(quoted(title), quoted(summary).slice(0, MAX_SUMMARY));
