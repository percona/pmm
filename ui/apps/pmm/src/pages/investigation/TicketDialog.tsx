import { zodResolver } from '@hookform/resolvers/zod';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogContentText from '@mui/material/DialogContentText';
import Stack from '@mui/material/Stack';
import { Dialog, DialogTitle, TextInput } from '@percona/peak-ui';
import { useUpdateInvestigation } from 'hooks/api/useAssistant';
import { type FC, useId } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { Investigation } from 'types/assistant.types';
import { Messages as InvestigationMessages } from 'webmcp/assistant/investigations/investigations.messages';
import { Messages } from './InvestigationPage.messages';
import { ticketSchema, type TicketValues } from './InvestigationPage.utils';

interface TicketDialogProps {
  investigation: Investigation;
  onClose: () => void;
}

export const TicketDialog: FC<TicketDialogProps> = ({
  investigation: { investigationId, ticketId, ticketUrl },
  onClose,
}) => {
  const titleId = useId();
  const { mutate: update, isPending } = useUpdateInvestigation();
  const methods = useForm<TicketValues>({
    resolver: zodResolver(ticketSchema),
    defaultValues: { ticketId, ticketUrl },
  });

  // On failure the API interceptor shows the error, and the dialog stays to try again.
  const save = (ticket: Partial<TicketValues>) =>
    update({ investigationId, ...ticket }, { onSuccess: onClose });

  return (
    <Dialog
      open
      onClose={onClose}
      aria-labelledby={titleId}
      maxWidth="sm"
      fullWidth
    >
      <FormProvider {...methods}>
        <form noValidate onSubmit={methods.handleSubmit(save)}>
          <DialogTitle id={titleId} onClose={onClose}>
            {ticketId ? Messages.editTicket : Messages.addTicket}
          </DialogTitle>
          <DialogContent>
            <Stack gap={2}>
              <DialogContentText>{Messages.ticketHelp}</DialogContentText>
              <TextInput
                name="ticketId"
                label={InvestigationMessages.ticket}
                isRequired
                textFieldProps={{
                  autoFocus: true,
                  fullWidth: true,
                  helperText: Messages.ticketIdHelp,
                  sx: { mt: 0 },
                }}
              />
              <TextInput
                name="ticketUrl"
                label={Messages.ticketUrl}
                textFieldProps={{
                  fullWidth: true,
                  helperText: Messages.ticketUrlHelp,
                  sx: { mt: 0 },
                }}
              />
            </Stack>
          </DialogContent>
          <DialogActions>
            {ticketId && (
              <Button
                variant="text"
                color="error"
                disabled={isPending}
                onClick={() => save({ ticketId: '' })}
                sx={{ mr: 'auto' }}
              >
                {Messages.removeTicket}
              </Button>
            )}
            <Button variant="text" onClick={onClose}>
              {InvestigationMessages.cancel}
            </Button>
            <Button type="submit" variant="contained" disabled={isPending}>
              {InvestigationMessages.submit}
            </Button>
          </DialogActions>
        </form>
      </FormProvider>
    </Dialog>
  );
};
