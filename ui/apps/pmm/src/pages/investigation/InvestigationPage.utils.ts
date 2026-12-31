import type { Investigation } from 'types/assistant.types';
import { parseHttpUrl } from 'webmcp/assistant/export/ticketUrl';
import { Messages as InvestigationMessages } from 'webmcp/assistant/investigations/investigations.messages';
import { z } from 'zod';
import { Messages } from './InvestigationPage.messages';

const MAX_SUMMARY = 2000;

// What PMM Server takes.
const MAX_TICKET_ID = 100;
const MAX_TICKET_URL = 2048;

const isTicketAddress = (value: string) => {
  const url = parseHttpUrl(value);
  return !!url && !url.username && !url.password;
};

export const ticketSchema = z.object({
  ticketId: z
    .string()
    .trim()
    .min(1, Messages.ticketRequired)
    .max(MAX_TICKET_ID, InvestigationMessages.tooLong(MAX_TICKET_ID)),
  ticketUrl: z
    .string()
    .trim()
    .max(MAX_TICKET_URL, InvestigationMessages.tooLong(MAX_TICKET_URL))
    .refine((value) => value === '' || isTicketAddress(value), {
      message: Messages.ticketUrlInvalid,
    }),
});

export type TicketValues = z.infer<typeof ticketSchema>;

// Another user can have written the text: on one line and inside quotes, it reads as the quote that it is.
const quoted = (text: string) => text.replace(/["\s]+/g, ' ').trim();

// The question that starts a new chat about an investigation.
export const askPrompt = ({
  title,
  summary,
}: Pick<Investigation, 'title' | 'summary'>) =>
  Messages.askPrompt(quoted(title), quoted(summary).slice(0, MAX_SUMMARY));
