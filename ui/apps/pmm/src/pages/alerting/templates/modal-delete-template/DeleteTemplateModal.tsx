import type { FC } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { enqueueSnackbar } from 'notistack';
import { useDeleteTemplate } from 'hooks/api/useAlertTemplates';
import type { Template } from 'types/alert-templates.types';
import { Messages } from './DeleteTemplateModal.messages';

interface Props {
  open: boolean;
  template: Template | null;
  onClose: () => void;
  onDeleted?: (template: Template) => void;
}

export const DeleteTemplateModal: FC<Props> = ({
  open,
  template,
  onClose,
  onDeleted,
}) => {
  const { mutate: deleteTemplate, isPending } = useDeleteTemplate();

  if (!template) {
    return null;
  }

  const handleDelete = () =>
    deleteTemplate(
      { name: template.name },
      {
        onSuccess: () => {
          enqueueSnackbar(Messages.success, { variant: 'success' });
          onDeleted?.(template);
          onClose();
        },
      }
    );

  return (
    <Dialog
      data-testid="delete-template-modal"
      open={open}
      onClose={onClose}
      maxWidth="sm"
      fullWidth
      loading={isPending}
    >
      <DialogTitle onClose={onClose}>{Messages.title}</DialogTitle>
      <DialogContent>
        <Stack gap={1.5}>
          <Paper
            variant="outlined"
            sx={{ px: 1.75, py: 1.5 }}
            data-testid="delete-template-name"
          >
            <Typography fontWeight={500}>
              {template.summary || template.name}
            </Typography>
            <Typography
              variant="caption"
              color="text.secondary"
              fontFamily="Roboto Mono, monospace"
            >
              {template.name}
            </Typography>
          </Paper>
          <Typography>{Messages.content}</Typography>
          <Alert severity="info">{Messages.rulesKeepWorking}</Alert>
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button
          variant="text"
          data-testid="delete-template-cancel"
          onClick={onClose}
        >
          {Messages.cancel}
        </Button>
        <Button
          variant="contained"
          color="error"
          startIcon={<DeleteOutlineIcon />}
          data-testid="delete-template-confirm"
          disabled={isPending}
          onClick={handleDelete}
        >
          {Messages.confirm}
        </Button>
      </DialogActions>
    </Dialog>
  );
};

export default DeleteTemplateModal;
