import DeleteOutline from '@mui/icons-material/DeleteOutline';
import Button from '@mui/material/Button';
import { DeleteModal } from 'components/delete-modal';
import { useDeleteAllConversations } from 'hooks/api/useAssistant';
import { type FC, useState } from 'react';
import { useAssistant } from '../assistantContext';
import { Messages } from './history.messages';

interface DeleteAllChatsProps {
  onDeleted?: () => void;
}

export const DeleteAllChats: FC<DeleteAllChatsProps> = ({ onDeleted }) => {
  const { discardChats } = useAssistant();
  const { mutateAsync: deleteAll } = useDeleteAllConversations();
  const [open, setOpen] = useState(false);

  const confirm = async () => {
    try {
      await deleteAll();
    } catch {
      // The API interceptor already notified the error
      return;
    }
    discardChats();
    setOpen(false);
    onDeleted?.();
  };

  return (
    <>
      <Button
        size="small"
        color="error"
        startIcon={<DeleteOutline />}
        onClick={() => setOpen(true)}
        sx={{ alignSelf: 'flex-start' }}
      >
        {Messages.deleteAll}
      </Button>
      <DeleteModal
        open={open}
        testId="assistant-delete-chats"
        title={Messages.deleteAll}
        message={Messages.deleteAllMessage}
        confirmLabel={Messages.deleteAll}
        onConfirm={confirm}
        onClose={() => setOpen(false)}
      />
    </>
  );
};
