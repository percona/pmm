import { zodResolver } from '@hookform/resolvers/zod';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Stack from '@mui/material/Stack';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { useUpdateInvestigation } from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import { type FC, useId } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { Investigation } from 'types/assistant.types';
import { InvestigationFields } from 'webmcp/assistant/investigations/InvestigationFields';
import {
  investigationTextsSchema,
  type InvestigationTexts,
} from 'webmcp/assistant/investigations/investigationForm';
import { Messages } from 'webmcp/assistant/investigations/investigations.messages';
import { Messages as PageMessages } from './InvestigationPage.messages';

interface EditDialogProps {
  investigation: Investigation;
  onClose: () => void;
}

export const EditDialog: FC<EditDialogProps> = ({
  investigation: { investigationId, title, summary, rootCause, fix, shared },
  onClose,
}) => {
  const titleId = useId();
  const { mutate: update, isPending } = useUpdateInvestigation();
  const methods = useForm<InvestigationTexts>({
    resolver: zodResolver(investigationTextsSchema),
    defaultValues: { title, summary, rootCause, fix },
  });

  return (
    <Dialog
      open
      onClose={onClose}
      aria-labelledby={titleId}
      maxWidth="md"
      fullWidth
    >
      <FormProvider {...methods}>
        <form
          noValidate
          onSubmit={methods.handleSubmit((texts) =>
            // On failure the API interceptor shows the error, and the texts stay to try again.
            update(
              { investigationId, ...texts },
              {
                onSuccess: (updated) => {
                  // PMM Server does this when its author has other permissions than before.
                  if (shared && !updated.shared) {
                    enqueueSnackbar(PageMessages.becamePrivate, {
                      variant: 'warning',
                    });
                  }
                  onClose();
                },
              }
            )
          )}
        >
          <DialogTitle id={titleId} onClose={onClose}>
            {Messages.editTitle}
          </DialogTitle>
          <DialogContent>
            <Stack gap={2} sx={{ pt: 1 }}>
              <InvestigationFields />
            </Stack>
          </DialogContent>
          <DialogActions>
            <Button variant="text" onClick={onClose}>
              {Messages.cancel}
            </Button>
            <Button type="submit" variant="contained" disabled={isPending}>
              {Messages.submit}
            </Button>
          </DialogActions>
        </form>
      </FormProvider>
    </Dialog>
  );
};
