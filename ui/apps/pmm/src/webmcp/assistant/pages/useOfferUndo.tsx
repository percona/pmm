import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import { useUpdatePage } from 'hooks/api/useAssistant';
import { closeSnackbar, enqueueSnackbar } from 'notistack';
import type { AssistantPage } from 'types/assistant.types';
import { Messages } from './pages.messages';
import { saveError } from './saveError';

const SHOWN_MS = 10_000;

const undoKey = ({ pageId, revision }: AssistantPage) =>
  `page-undo-${pageId}-${revision}`;

// Says that a page was changed, with a button that takes the change back. Only the last change of a page has one.
export const useOfferUndo = () => {
  const { mutateAsync: update } = useUpdatePage();

  return (previous: AssistantPage, saved: AssistantPage) => {
    const key = undoKey(saved);
    const undo = async () => {
      closeSnackbar(key);
      try {
        await update({
          pageId: saved.pageId,
          revision: saved.revision,
          title: previous.title,
          content: previous.content,
        });
      } catch (err) {
        enqueueSnackbar(saveError(err), { variant: 'error' });
      }
    };

    closeSnackbar(undoKey(previous));
    enqueueSnackbar(Messages.changed, {
      key,
      autoHideDuration: SHOWN_MS,
      // PMM's own snackbar leaves out the action.
      content: () => (
        <Alert
          severity="success"
          action={
            <Button size="small" color="inherit" onClick={() => void undo()}>
              {Messages.undo}
            </Button>
          }
        >
          {Messages.changed}
        </Alert>
      ),
    });
  };
};
