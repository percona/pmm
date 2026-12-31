import { zodResolver } from '@hookform/resolvers/zod';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import Skeleton from '@mui/material/Skeleton';
import Stack from '@mui/material/Stack';
import type { ChatMessage } from '@mui/x-chat/headless';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import {
  useInvestigationToUpdate,
  useUpdateInvestigation,
} from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { enqueueSnackbar } from 'notistack';
import { type FC, useEffect, useId, useState } from 'react';
import { FormProvider, useForm } from 'react-hook-form';
import type { SavedInvestigation } from 'types/assistant.types';
import { LoadError } from '../LoadError';
import { DraftStatus } from './DraftStatus';
import { parseEvidence } from './evidence';
import { EvidenceField } from './EvidenceField';
import { InvestigationFields } from './InvestigationFields';
import {
  investigationSchema,
  type InvestigationValues,
  isSame,
  toChanges,
  toValues,
} from './investigationForm';
import { Messages } from './investigations.messages';
import { useDraft } from './useDraft';
import { useEvidence } from './useEvidence';

interface UpdateDialogProps {
  investigationId: string;
  // The chat, as it was when the dialog opened.
  messages: ChatMessage[];
  onUpdated: () => void;
  onClose: () => void;
}

const UpdateForm: FC<
  Omit<UpdateDialogProps, 'investigationId'> & { saved: SavedInvestigation }
> = ({ saved: { investigation, evidence: json }, messages, ...props }) => {
  const { onUpdated, onClose } = props;
  const { investigationId, shared } = investigation;
  const formId = useId();
  const timezone = useTimezone();
  const [savedEvidence] = useState(() => parseEvidence(json));
  const evidence = useEvidence(messages, savedEvidence);
  const [savedValues] = useState(() => toValues(investigation, timezone));
  const {
    draft,
    error: draftError,
    isDrafting,
  } = useDraft(messages, { investigation, answers: savedEvidence.answers });
  const { mutate: update, isPending: isSaving } = useUpdateInvestigation();
  const methods = useForm<InvestigationValues>({
    resolver: zodResolver(investigationSchema),
    defaultValues: savedValues,
  });
  const { handleSubmit, reset, getValues } = methods;

  useEffect(() => {
    if (draft) {
      // What the user typed in the meantime stays.
      reset({ ...getValues(), ...draft }, { keepDirtyValues: true });
    }
  }, [draft, getValues, reset]);

  const isUnchanged =
    !!draft &&
    (Object.keys(savedValues) as (keyof InvestigationValues)[]).every((name) =>
      isSame(savedValues[name], draft[name])
    );

  const onSubmit = (values: InvestigationValues) =>
    // On failure the API interceptor shows the error, and the texts stay to try again.
    update(
      {
        investigationId,
        ...toChanges(values, savedValues, timezone),
        evidence: evidence.toJson(),
        fromConversation: true,
      },
      {
        onSuccess: (updated) => {
          if (shared && !updated.shared) {
            enqueueSnackbar(Messages.updateEndedSharing, {
              variant: 'warning',
            });
          } else {
            enqueueSnackbar(Messages.updated, { variant: 'success' });
          }
          onUpdated();
        },
      }
    );

  return (
    <>
      <DialogContent>
        <FormProvider {...methods}>
          <Stack
            component="form"
            id={formId}
            noValidate
            gap={2}
            onSubmit={handleSubmit(onSubmit)}
          >
            <DraftStatus
              isDrafting={isDrafting}
              drafting={Messages.updateDrafting}
              failure={
                draftError
                  ? Messages.updateFailed(draftError.message)
                  : undefined
              }
              ready={
                isUnchanged ? Messages.updateUnchanged : Messages.updateReady
              }
            />
            {shared && <Alert severity="info">{Messages.updateShared}</Alert>}
            <InvestigationFields
              draft={draft}
              isDrafting={isDrafting}
              saved={{ investigation, values: savedValues }}
            />
            <EvidenceField
              evidence={evidence}
              help={Messages.updateEvidenceHelp}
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
          form={formId}
          variant="contained"
          disabled={isSaving || evidence.isLoading}
        >
          {Messages.submit}
        </Button>
      </DialogActions>
    </>
  );
};

// Takes the newer answers of a chat into an investigation that was saved from it, once the user checked the proposed texts.
export const UpdateInvestigationDialog: FC<UpdateDialogProps> = ({
  investigationId,
  ...props
}) => {
  const titleId = useId();
  const { data, error, isFetching, refetch } =
    useInvestigationToUpdate(investigationId);

  const renderContent = () => {
    if (data) {
      return <UpdateForm saved={data} {...props} />;
    }
    return (
      <DialogContent>
        {error && !isFetching ? (
          <LoadError
            message={Messages.updateLoadFailed}
            onRetry={() => void refetch()}
          />
        ) : (
          <Skeleton
            variant="rounded"
            height={240}
            role="status"
            aria-label={Messages.updateLoading}
          />
        )}
      </DialogContent>
    );
  };

  return (
    <Dialog
      open
      onClose={props.onClose}
      aria-labelledby={titleId}
      maxWidth="md"
      fullWidth
    >
      <DialogTitle id={titleId} onClose={props.onClose}>
        {Messages.updateTitle}
      </DialogTitle>
      {renderContent()}
    </Dialog>
  );
};
