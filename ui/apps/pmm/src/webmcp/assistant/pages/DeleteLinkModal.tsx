import { DeleteModal } from 'components/delete-modal';
import { useDeleteShare } from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import type { FC } from 'react';
import { Messages } from './pages.messages';

interface DeleteLinkModalProps {
  // The link to delete; closed without one.
  shareId?: string;
  onDeleted?: () => void;
  onClose: () => void;
}

export const DeleteLinkModal: FC<DeleteLinkModalProps> = ({
  shareId,
  onDeleted,
  onClose,
}) => {
  const { mutateAsync: deleteShare } = useDeleteShare();

  const confirm = async () => {
    if (!shareId) {
      return;
    }
    try {
      await deleteShare(shareId);
    } catch {
      // The API interceptor already notified the error.
      return;
    }
    enqueueSnackbar(Messages.linkDeleted, { variant: 'success' });
    onClose();
    onDeleted?.();
  };

  return (
    <DeleteModal
      open={!!shareId}
      testId="delete-page-link"
      title={Messages.deleteLinkTitle}
      message={Messages.deleteLinkMessage}
      confirmLabel={Messages.deleteLink}
      onConfirm={confirm}
      onClose={onClose}
    />
  );
};
