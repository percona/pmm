import { zodResolver } from '@hookform/resolvers/zod';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import type { ChatMessage } from '@mui/x-chat/headless';
import { Chip, Dialog, DialogTitle, SwitchInput } from '@percona/peak-ui';
import { useQuery } from '@tanstack/react-query';
import { isAxiosError } from 'axios';
import { useCreateInvestigation } from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import { type FC, useEffect, useId, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { ApiErrorResponse } from 'types/api.types';
import type { Investigation } from 'types/assistant.types';
import { z } from 'zod';
import { useAssistant } from '../assistantContext';
import { servicesFromParts } from '../steps/steps';
import { useToolTitles } from '../steps/useToolTitles';
import { draftInvestigation } from './draft';
import { evidenceFromMessages } from './evidence';
import { EvidencePicker } from './EvidencePicker';
import { InvestigationFields } from './InvestigationFields';
import { investigationTextsSchema } from './investigationForm';
import { Messages } from './investigations.messages';

// What PMM Server takes.
const MAX_SERVICES = 50;
const MAX_SERVICE_NAME = 256;

const formSchema = investigationTextsSchema.extend({ shared: z.boolean() });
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
  const { chat, unsavedChats } = useAssistant();
  const unsaved = unsavedChats.find((other) => other.chat.key === chat.key);
  const titles = useToolTitles();
  const [evidence] = useState(() => evidenceFromMessages(messages, titles));
  const [selected, setSelected] = useState(
    () => new Set(evidence.filter(({ type }) => type === 'block'))
  );
  const [services] = useState(() =>
    [...new Set(messages.flatMap(({ parts }) => servicesFromParts(parts)))]
      .filter(({ length }) => length <= MAX_SERVICE_NAME)
      .slice(0, MAX_SERVICES)
  );
  // Why PMM Server refused to share it.
  const [refusal, setRefusal] = useState('');
  const { mutate: create, isPending: isSaving } = useCreateInvestigation();
  const {
    data: draft,
    error: draftError,
    isPending: isDrafting,
  } = useQuery({
    queryKey: ['assistant:investigation-draft', id],
    queryFn: ({ signal }) => draftInvestigation(messages, signal),
    gcTime: 0,
    staleTime: Infinity,
  });
  const methods = useForm<FormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: {
      title: '',
      summary: '',
      rootCause: '',
      fix: '',
      shared: false,
    },
  });
  const { handleSubmit, reset, getValues, setValue } = methods;

  useEffect(() => {
    if (draft) {
      // What the user typed in the meantime stays.
      reset({ ...getValues(), ...draft }, { keepDirtyValues: true });
    }
  }, [draft, getValues, reset]);

  const onSubmit = (values: FormValues) =>
    create(
      {
        ...values,
        status: 'open',
        serviceNames: services,
        evidence: JSON.stringify(evidence.filter((item) => selected.has(item))),
        drafted: !!draft,
        // PMM Server shares only what it can check: a chat that it doesn't have is named too.
        conversationId:
          unsaved?.saver.getConversationId() ?? chat.conversationId ?? '',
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

  const renderDraftState = () => {
    if (isDrafting) {
      return (
        <Stack direction="row" alignItems="center" gap={1} role="status">
          <CircularProgress size={16} aria-hidden />
          <Typography variant="body2">{Messages.drafting}</Typography>
        </Stack>
      );
    }
    return draftError ? (
      <Alert severity="warning">
        {Messages.draftFailed(draftError.message)}
      </Alert>
    ) : (
      <Typography variant="body2" role="status">
        {Messages.draftReady}
      </Typography>
    );
  };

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
            {renderDraftState()}
            <InvestigationFields draft={draft} />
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
            <Box>
              <Typography
                id={`${id}-evidence`}
                variant="subtitle2"
                component="h3"
              >
                {Messages.evidence}
              </Typography>
              <Typography variant="body2" color="text.secondary">
                {evidence.length > 0
                  ? Messages.evidenceHelp
                  : Messages.noEvidence}
              </Typography>
              <EvidencePicker
                labelledBy={`${id}-evidence`}
                items={evidence}
                selected={selected}
                onChange={setSelected}
              />
            </Box>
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
          disabled={isSaving}
        >
          {Messages.submit}
        </Button>
      </DialogActions>
    </Dialog>
  );
};
