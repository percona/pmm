import { zodResolver } from '@hookform/resolvers/zod';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { ChatMessage } from '@mui/x-chat/headless';
import { Chip, Dialog, DialogTitle, SwitchInput } from '@percona/peak-ui';
import { isAxiosError } from 'axios';
import { useCreateInvestigation } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { enqueueSnackbar } from 'notistack';
import { type FC, useEffect, useId, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { ApiErrorResponse } from 'types/api.types';
import type { Investigation } from 'types/assistant.types';
import { z } from 'zod';
import { questionData } from '../history/modelHistory';
import { useConversationId } from '../history/useConversationId';
import { servicesFromParts } from '../steps/steps';
import { DraftStatus } from './DraftStatus';
import { EvidenceField } from './EvidenceField';
import { InvestigationFields } from './InvestigationFields';
import {
  EMPTY_VALUES,
  investigationSchema,
  toContent,
} from './investigationForm';
import { Messages } from './investigations.messages';
import { useDraft } from './useDraft';
import { useEvidence } from './useEvidence';

// What PMM Server takes.
const MAX_SERVICES = 50;
const MAX_SERVICE_NAME = 256;
const MAX_ALERT_RULES = 20;

const formSchema = investigationSchema.extend({ shared: z.boolean() });
type FormValues = z.output<typeof formSchema>;

interface SaveInvestigationDialogProps {
  // The chat, as it was when the dialog opened.
  messages: ChatMessage[];
  onSaved: (investigation: Investigation) => void;
  onClose: () => void;
}

// Saves what a chat found out. The model drafts the texts once, and PMM collects the evidence and the services.
export const SaveInvestigationDialog: FC<SaveInvestigationDialogProps> = ({
  messages,
  onSaved,
  onClose,
}) => {
  const id = useId();
  const conversationId = useConversationId();
  const timezone = useTimezone();
  const evidence = useEvidence(messages);
  const [services] = useState(() =>
    [...new Set(messages.flatMap(({ parts }) => servicesFromParts(parts)))]
      .filter(({ length }) => length <= MAX_SERVICE_NAME)
      .slice(0, MAX_SERVICES)
  );
  // Why PMM Server refused to share it.
  const [refusal, setRefusal] = useState('');
  const { mutate: create, isPending: isSaving } = useCreateInvestigation();
  const { draft, error: draftError, isDrafting } = useDraft(messages);
  const methods = useForm<FormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: { ...EMPTY_VALUES, shared: false },
  });
  const { handleSubmit, reset, getValues, setValue } = methods;

  useEffect(() => {
    if (draft) {
      // What the user typed in the meantime stays.
      reset({ ...getValues(), ...draft }, { keepDirtyValues: true });
    }
  }, [draft, getValues, reset]);

  const onSubmit = ({ shared, ...values }: FormValues) =>
    create(
      {
        ...toContent(values, timezone),
        shared,
        status: 'open',
        serviceNames: services,
        alertRuleUids: [
          ...new Set(
            messages.flatMap(
              (message) => questionData(message).alertRuleUids ?? []
            )
          ),
        ].slice(0, MAX_ALERT_RULES),
        evidence: evidence.toJson(),
        drafted: !!draft,
        // PMM Server shares only what it can check: a chat that it doesn't have is named too.
        conversationId: conversationId ?? '',
      },
      {
        onSuccess: (investigation) => {
          enqueueSnackbar(Messages.saved, { variant: 'success' });
          onSaved(investigation);
        },
        onError: (error) => {
          const message = isAxiosError<ApiErrorResponse>(error)
            ? error.response?.data.message
            : undefined;
          if (
            message === Messages.notShareable ||
            message === Messages.noSavedChat
          ) {
            setValue('shared', false);
            setRefusal(message);
          }
        },
      }
    );

  return (
    <Dialog
      open
      onClose={onClose}
      aria-labelledby={`${id}-title`}
      maxWidth="md"
      fullWidth
    >
      <DialogTitle id={`${id}-title`} onClose={onClose}>
        {Messages.dialogTitle}
      </DialogTitle>
      <DialogContent>
        <FormProvider {...methods}>
          <Stack
            component="form"
            id={`${id}-form`}
            noValidate
            gap={2}
            onSubmit={handleSubmit(onSubmit)}
          >
            <DraftStatus
              isDrafting={isDrafting}
              drafting={Messages.drafting}
              failure={
                draftError
                  ? Messages.draftFailed(draftError.message)
                  : undefined
              }
              ready={Messages.draftReady}
            />
            <InvestigationFields draft={draft} isDrafting={isDrafting} />
            {services.length > 0 && (
              <Stack gap={0.5}>
                <Typography variant="subtitle2" component="h3">
                  {Messages.services}
                </Typography>
                <Stack direction="row" flexWrap="wrap" gap={1}>
                  {services.map((name) => (
                    <Chip key={name} size="small" label={name} />
                  ))}
                </Stack>
              </Stack>
            )}
            <EvidenceField evidence={evidence} help={Messages.evidenceHelp} />
            <SwitchInput
              name="shared"
              label={Messages.share}
              labelCaption={refusal || Messages.shareHelp}
              switchFieldProps={{ disabled: !!refusal }}
            />
          </Stack>
        </FormProvider>
      </DialogContent>
      <DialogActions>
        <Button variant="text" onClick={onClose}>
          {Messages.cancel}
        </Button>
        <Button
          type="submit"
          form={`${id}-form`}
          variant="contained"
          disabled={isSaving || evidence.isLoading}
        >
          {Messages.submit}
        </Button>
      </DialogActions>
    </Dialog>
  );
};
