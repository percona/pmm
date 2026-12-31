import { zodResolver } from '@hookform/resolvers/zod';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Box from '@mui/material/Box';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { useUpdateInvestigation } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { enqueueSnackbar } from 'notistack';
import { type FC, useId, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { Investigation } from 'types/assistant.types';
import { InvestigationFields } from 'webmcp/assistant/investigations/InvestigationFields';
import {
  investigationSchema,
  type InvestigationValues,
  toChanges,
  toValues,
} from 'webmcp/assistant/investigations/investigationForm';
import { Messages } from 'webmcp/assistant/investigations/investigations.messages';
import { Messages as PageMessages } from './InvestigationPage.messages';

interface EditDialogProps {
  investigation: Investigation;
  onClose: () => void;
}

export const EditDialog: FC<EditDialogProps> = ({ investigation, onClose }) => {
  const { investigationId, shared } = investigation;
  const titleId = useId();
  const timezone = useTimezone();
  const [saved] = useState(() => toValues(investigation, timezone));
  const { mutate: update, isPending } = useUpdateInvestigation();
  const methods = useForm<InvestigationValues>({
    resolver: zodResolver(investigationSchema),
    defaultValues: saved,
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
          onSubmit={methods.handleSubmit((values) =>
            // On failure the API interceptor shows the error, and the texts stay to try again.
            update(
              { investigationId, ...toChanges(values, saved, timezone) },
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
            <Box sx={{ pt: 1 }}>
              <InvestigationFields />
            </Box>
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
