import Link from '@mui/material/Link';
import type { FC } from 'react';
import type { Investigation } from 'types/assistant.types';
import { parseHttpUrl } from '../export/ticketUrl';

// A link when PMM knows the address of the ticket.
export const TicketName: FC<Pick<Investigation, 'ticketId' | 'ticketUrl'>> = ({
  ticketId,
  ticketUrl,
}) => {
  const href = parseHttpUrl(ticketUrl)?.href;
  return href ? (
    <Link href={href} target="_blank" rel="noopener noreferrer">
      {ticketId}
    </Link>
  ) : (
    ticketId
  );
};
