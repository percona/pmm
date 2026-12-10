import { useEffect, useRef, useState, type FC } from 'react';
import Alert from '@mui/material/Alert';
import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogContentText from '@mui/material/DialogContentText';
import Stack from '@mui/material/Stack';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import {
  useBlocker,
  useLocation,
  useNavigate,
  useParams,
  useSearchParams,
} from 'react-router-dom';
import { Page } from 'components/page';
import { useAlertTemplates } from 'hooks/api/useAlertTemplates';
import { PMM_ALERTING_TEMPLATES_PATH } from 'lib/constants';
import { OrgRole } from 'types/user.types';
import { toDuplicateYaml } from 'utils/alert-templates.utils';
import { TemplateEditor } from './TemplateEditor';
import { Messages } from './TemplateEditor.messages';
import {
  TemplateEditorMode,
  type TemplateEditorLocationState,
} from './TemplateEditor.types';

export const TemplateEditorPage: FC = () => {
  const { name } = useParams();
  const [searchParams] = useSearchParams();
  const from = searchParams.get('from');
  const navigate = useNavigate();
  const location = useLocation();
  const listSearch: string =
    (location.state as TemplateEditorLocationState | null)?.listSearch ?? '';
  const { data, isFetchedAfterMount } = useAlertTemplates({ reload: true });
  const templates = data?.templates ?? [];
  const sourceName = name ?? from;
  const template = sourceName
    ? templates.find((t) => t.name === sourceName)
    : undefined;
  const mode = name
    ? TemplateEditorMode.EDIT
    : from
      ? TemplateEditorMode.DUPLICATE
      : TemplateEditorMode.CREATE;

  // Seeded once, so a refetch of the list can't replace the user's edits.
  const [initialYaml, setInitialYaml] = useState<string | null>(null);
  useEffect(() => {
    if (initialYaml !== null || !isFetchedAfterMount) {
      return;
    }
    if (mode === TemplateEditorMode.CREATE) {
      setInitialYaml('');
    } else if (template) {
      setInitialYaml(
        mode === TemplateEditorMode.EDIT
          ? template.yaml
          : toDuplicateYaml(
              template,
              templates.map((t) => t.name)
            )
      );
    }
  }, [initialYaml, isFetchedAfterMount, mode, template, templates]);

  const [dirty, setDirty] = useState(false);
  const leaving = useRef(false);
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      dirty &&
      !leaving.current &&
      currentLocation.pathname !== nextLocation.pathname
  );

  useEffect(() => {
    if (!dirty) {
      return;
    }
    const warn = (event: BeforeUnloadEvent) => event.preventDefault();
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [dirty]);

  // Returns to the list with the filters it had when the editor opened.
  const backToList = () =>
    navigate(
      listSearch
        ? `${PMM_ALERTING_TEMPLATES_PATH}?${listSearch}`
        : PMM_ALERTING_TEMPLATES_PATH
    );

  const notFound = isFetchedAfterMount && !!sourceName && !template;

  return (
    <Page
      title={Messages.title[mode]}
      roles={[OrgRole.Editor, OrgRole.Admin]}
      fillViewport
    >
      {!isFetchedAfterMount && (
        <Stack alignItems="center" py={4}>
          <CircularProgress />
        </Stack>
      )}
      {notFound && <Alert severity="error">{Messages.notFound}</Alert>}
      {initialYaml !== null && !notFound && (
        <TemplateEditor
          mode={mode}
          initialYaml={initialYaml}
          template={template}
          onDirtyChange={setDirty}
          onSaved={() => {
            leaving.current = true;
            backToList();
          }}
          onCancel={backToList}
        />
      )}
      <Dialog
        open={blocker.state === 'blocked'}
        onClose={() => blocker.reset?.()}
        maxWidth="xs"
        data-testid="template-editor-discard-dialog"
      >
        <DialogTitle onClose={() => blocker.reset?.()}>
          {Messages.discard.title}
        </DialogTitle>
        <DialogContent>
          <DialogContentText>{Messages.discard.content}</DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button
            variant="text"
            data-testid="template-editor-keep-editing"
            onClick={() => blocker.reset?.()}
          >
            {Messages.discard.keep}
          </Button>
          <Button
            variant="contained"
            color="error"
            data-testid="template-editor-discard"
            onClick={() => blocker.proceed?.()}
          >
            {Messages.discard.confirm}
          </Button>
        </DialogActions>
      </Dialog>
    </Page>
  );
};
