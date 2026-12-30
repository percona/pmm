import AutoAwesome from '@mui/icons-material/AutoAwesome';
import ContentCopy from '@mui/icons-material/ContentCopy';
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
import type { EvidenceItem } from 'webmcp/assistant/investigations/evidence';
import { toMarkdown } from 'webmcp/assistant/investigations/toMarkdown';
import { useAssistantAvailable } from 'webmcp/assistant/useAssistantAvailable';
import { EditDialog } from './EditDialog';
import { Messages } from './InvestigationPage.messages';
import { askPrompt } from './InvestigationPage.utils';

interface InvestigationActionsProps {
  investigation: Investigation;
  evidence: EvidenceItem[];
}

// What the reader can do with an investigation. Only its author can change it, and PMM administrators can delete a shared one.
export const InvestigationActions: FC<InvestigationActionsProps> = ({
  investigation,
  evidence,
}) => {
  const {
    investigationId,
    title,
    status,
    author,
    isAuthor,
    canDelete,
    conversationId,
  } = investigation;
  const navigate = useNavigate();
  const { openChat, askInNewChat } = useAssistant();
  const assistantAvailable = useAssistantAvailable();
  const { mutate: update, isPending: isUpdating } = useUpdateInvestigation();
  const { mutateAsync: remove } = useDeleteInvestigation();
  const [isEditing, setIsEditing] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(toMarkdown(investigation, evidence));
      enqueueSnackbar(Messages.copied, { variant: 'success' });
    } catch {
      enqueueSnackbar(Messages.copyFailed, { variant: 'error' });
    }
  };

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
    <Stack direction="row" flexWrap="wrap" gap={1}>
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
        </>
      )}
      <Button
        size="small"
        startIcon={<ContentCopy />}
        onClick={() => void copy()}
      >
        {Messages.copy}
      </Button>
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
