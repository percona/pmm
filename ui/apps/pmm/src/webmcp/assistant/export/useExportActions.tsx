import ConfirmationNumberOutlined from '@mui/icons-material/ConfirmationNumberOutlined';
import ContentCopy from '@mui/icons-material/ContentCopy';
import Print from '@mui/icons-material/Print';
import { useAssistantSettings } from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import type { ReactNode } from 'react';
import { Messages } from './export.messages';
import { ticketUrl } from './ticketUrl';

export interface ExportOptions {
  title: string;
  // All of it as Markdown, with the data that shows.
  toText: () => string;
  onPrint: () => void;
  // Who can open the address of this page, which goes into a ticket.
  linkHelp: string;
  // After the form for a new ticket opened.
  onTicketOpened?: () => void;
}

export interface ExportAction {
  label: string;
  icon: ReactNode;
  help?: string;
  onClick: () => void;
}

// The ways to take a page or an investigation out of PMM.
export const useExportActions = ({
  title,
  toText,
  onPrint,
  linkHelp,
  onTicketOpened,
}: ExportOptions): ExportAction[] => {
  const { data: settings } = useAssistantSettings();
  const template = settings?.ticketUrlTemplate;

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(toText());
      enqueueSnackbar(Messages.copied, { variant: 'success' });
    } catch {
      enqueueSnackbar(Messages.copyFailed, { variant: 'error' });
    }
  };

  const createTicket = (template: string) => {
    const url = ticketUrl(template, {
      title,
      text: toText(),
      link: `${location.origin}${location.pathname}`,
    });
    if (url) {
      window.open(url, '_blank', 'noopener,noreferrer');
      onTicketOpened?.();
    } else {
      enqueueSnackbar(Messages.ticketFailed, { variant: 'error' });
    }
  };

  return [
    { label: Messages.copy, icon: <ContentCopy />, onClick: () => void copy() },
    { label: Messages.print, icon: <Print />, onClick: onPrint },
    ...(template
      ? [
          {
            label: Messages.createTicket,
            icon: <ConfirmationNumberOutlined />,
            help: linkHelp,
            onClick: () => createTicket(template),
          },
        ]
      : []),
  ];
};
