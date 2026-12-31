import AutoAwesome from '@mui/icons-material/AutoAwesome';
import AddLink from '@mui/icons-material/AddLink';
import DeleteOutline from '@mui/icons-material/DeleteOutline';
import EditOutlined from '@mui/icons-material/EditOutlined';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import { DeleteModal } from 'components/delete-modal';
import {
  useDeleteInvestigation,
  useUpdateInvestigation,
} from 'hooks/api/useAssistant';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import type { Investigation } from 'types/assistant.types';
import { useAssistant } from 'webmcp/assistant/assistantContext';
import { ExportButtons } from 'webmcp/assistant/export/ExportButtons';
import type { EvidenceItem } from 'webmcp/assistant/investigations/evidence';
import { toMarkdown } from 'webmcp/assistant/investigations/toMarkdown';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { EditDialog } from './EditDialog';
import { Messages } from './InvestigationPage.messages';
import { askPrompt } from './InvestigationPage.utils';
import { TicketDialog } from './TicketDialog';

interface InvestigationActionsProps {
  investigation: Investigation;
  evidence: EvidenceItem[];
  onPrint: () => void;
}

// What the reader can do with an investigation. Only its author can change it, and PMM administrators can delete a shared one.
export const InvestigationActions: FC<InvestigationActionsProps> = ({
  investigation,
  evidence,
  onPrint,
}) => {
  const {
    investigationId,
    title,
    status,
    author,
    isAuthor,
    shared,
    canDelete,
    conversationId,
    ticketId,
  } = investigation;
  const navigate = useNavigate();
  const { openChat, askInNewChat } = useAssistant();
  const assistantAvailable = useAssistantAvailable();
  const { mutate: update, isPending: isUpdating } = useUpdateInvestigation();
  const { mutateAsync: remove } = useDeleteInvestigation();
  const [isEditing, setIsEditing] = useState(false);
  const [isEditingTicket, setIsEditingTicket] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);

  const confirmDelete = async () => {
    try {
      await remove(investigationId);
    } catch {
      // The API interceptor already notified the error.
      return;
    }
    enqueueSnackbar(Messages.deleted, { variant: 'success' });
    void navigate(INVESTIGATIONS_PATH, { replace: true });
  };

  return (
    <Stack
      direction="row"
      flexWrap="wrap"
      gap={1}
      sx={{ displayPrint: 'none' }}
    >
      {assistantAvailable && (
        <Button
          size="small"
          variant="contained"
          startIcon={<AutoAwesome />}
          onClick={() =>
            conversationId
              ? openChat(conversationId)
              : askInNewChat(askPrompt(investigation))
          }
        >
          {conversationId ? Messages.continueInChat : Messages.ask}
        </Button>
      )}
      {isAuthor && (
        <>
          <Button
            size="small"
            variant="outlined"
            disabled={isUpdating}
            onClick={() =>
              update({
                investigationId,
                status: status === 'open' ? 'resolved' : 'open',
              })
            }
          >
            {status === 'open' ? Messages.resolve : Messages.reopen}
          </Button>
          <Button
            size="small"
            startIcon={<EditOutlined />}
            onClick={() => setIsEditing(true)}
          >
            {Messages.edit}
          </Button>
          <Button
            size="small"
            startIcon={<AddLink />}
            onClick={() => setIsEditingTicket(true)}
          >
            {ticketId ? Messages.editTicket : Messages.addTicket}
          </Button>
        </>
      )}
      <ExportButtons
        title={title}
        toText={() => toMarkdown(investigation, evidence)}
        onPrint={onPrint}
        linkHelp={shared ? Messages.ticketLink : Messages.privateTicketLink}
        onTicketOpened={
          isAuthor && !ticketId ? () => setIsEditingTicket(true) : undefined
        }
      />
      {canDelete && (
        <Button
          size="small"
          color="error"
          startIcon={<DeleteOutline />}
          onClick={() => setIsDeleting(true)}
        >
          {Messages.delete}
        </Button>
      )}
      {isEditing && (
        <EditDialog
          investigation={investigation}
          onClose={() => setIsEditing(false)}
        />
      )}
      {isEditingTicket && (
        <TicketDialog
          investigation={investigation}
          onClose={() => setIsEditingTicket(false)}
        />
      )}
      <DeleteModal
        open={isDeleting}
        testId="delete-investigation"
        title={Messages.deleteTitle}
        message={
          isAuthor
            ? Messages.deleteMessage(title)
            : Messages.deleteOfOtherMessage(title, author)
        }
        confirmLabel={Messages.delete}
        onConfirm={confirmDelete}
        onClose={() => setIsDeleting(false)}
      />
    </Stack>
  );
};
