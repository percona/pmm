import { useEffect, useRef, useState, type DragEvent, type FC } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Chip from '@mui/material/Chip';
import DialogActions from '@mui/material/DialogActions';
import DialogContent from '@mui/material/DialogContent';
import DialogContentText from '@mui/material/DialogContentText';
import Grid from '@mui/material/Grid';
import LinearProgress from '@mui/material/LinearProgress';
import Link from '@mui/material/Link';
import Paper from '@mui/material/Paper';
import Stack from '@mui/material/Stack';
import TextField from '@mui/material/TextField';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import PostAddOutlinedIcon from '@mui/icons-material/PostAddOutlined';
import UploadFileOutlinedIcon from '@mui/icons-material/UploadFileOutlined';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { enqueueSnackbar } from 'notistack';
import { ScriptEditorInput } from 'components/script-editor';
import {
  useCreateTemplate,
  useTemplateDryRun,
  useUpdateTemplate,
} from 'hooks/api/useAlertTemplates';
import type { Template } from 'types/alert-templates.types';
import { getApiErrorMessage } from 'utils/api.utils';
import { readFileAsText } from 'utils/file.utils';
import { TemplateOverview } from '../details-pane/TemplateOverview';
import { Messages } from './TemplateEditorDialog.messages';
import {
  EXAMPLE_TEMPLATE_YAML,
  TemplateEditorMode,
  getTemplateName,
  listTemplateChanges,
} from './TemplateEditorDialog.utils';

const DOCS_URL = 'https://per.co.na/alert_templates';
const EDITOR_MIN_HEIGHT = 420;

interface Props {
  open: boolean;
  mode: TemplateEditorMode;
  // YAML the editor starts with; empty for a new template.
  initialYaml: string;
  // The stored template, in edit mode.
  template?: Template;
  onClose: () => void;
}

const PreviewCard: FC<{ template: Template }> = ({ template }) => (
  <Paper variant="outlined" sx={{ p: 2 }}>
    <Stack gap={2}>
      <Stack gap={0.25}>
        <Typography variant="h6">
          {template.summary || template.name}
        </Typography>
        <Typography
          variant="body2"
          color="text.secondary"
          fontFamily="Roboto Mono, monospace"
        >
          {template.name}
        </Typography>
      </Stack>
      <TemplateOverview template={template} />
    </Stack>
  </Paper>
);

export const TemplateEditorDialog: FC<Props> = ({
  open,
  mode,
  initialYaml,
  template,
  onClose,
}) => {
  const isEdit = mode === TemplateEditorMode.EDIT;
  const [yaml, setYaml] = useState(initialYaml);
  const [nameLockHint, setNameLockHint] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setYaml(initialYaml);
      setNameLockHint(false);
      setSaveError(null);
      setConfirmDiscard(false);
    }
  }, [open, initialYaml]);

  const dryRun = useTemplateDryRun({
    yaml: open ? yaml : '',
    name: isEdit ? template?.name : undefined,
  });
  const { mutateAsync: createTemplate, isPending: isCreating } =
    useCreateTemplate();
  const { mutateAsync: updateTemplate, isPending: isUpdating } =
    useUpdateTemplate();
  const isSaving = isCreating || isUpdating;

  const dirty = yaml !== initialYaml;
  const preview = dryRun.data;
  const dryRunError =
    dryRun.error && !dryRun.isChecking
      ? getApiErrorMessage(dryRun.error, Messages.preview.error)
      : null;
  const changes =
    isEdit && template && preview?.[0]
      ? listTemplateChanges(template, preview[0])
      : [];
  const canSave =
    !!preview?.length &&
    !dryRun.isChecking &&
    !dryRun.error &&
    !isSaving &&
    (!isEdit || dirty);

  const changeYaml = (next: string) => {
    // A stored template keeps its name, so edits that touch the name line are refused.
    if (isEdit && getTemplateName(next) !== template?.name) {
      setNameLockHint(true);
      return;
    }
    setYaml(next);
    setSaveError(null);
  };

  const loadFile = async (file?: File) => {
    if (!file) {
      return;
    }
    try {
      changeYaml(await readFileAsText(file));
    } catch {
      enqueueSnackbar(Messages.editor.readError, { variant: 'error' });
    }
  };

  const handleDrop = (event: DragEvent<HTMLElement>) => {
    event.preventDefault();
    setDragging(false);
    loadFile(event.dataTransfer.files?.[0]);
  };

  const requestClose = () => {
    if (dirty && !isSaving) {
      setConfirmDiscard(true);
      return;
    }
    onClose();
  };

  const save = async () => {
    try {
      if (isEdit && template) {
        await updateTemplate({ name: template.name, yaml });
        enqueueSnackbar(Messages.success.edit, { variant: 'success' });
      } else {
        await createTemplate({ yaml });
        enqueueSnackbar(Messages.success.create, { variant: 'success' });
      }
      onClose();
    } catch (error) {
      setSaveError(
        getApiErrorMessage(
          error,
          isEdit ? Messages.error.edit : Messages.error.create
        )
      );
    }
  };

  const title = isEdit
    ? Messages.title.edit(template?.name ?? '')
    : Messages.title[mode];

  return (
    <>
      <Dialog
        data-testid="template-editor-dialog"
        open={open}
        onClose={requestClose}
        maxWidth="lg"
        fullWidth
        loading={isSaving}
      >
        <DialogTitle onClose={requestClose}>{title}</DialogTitle>
        <DialogContent>
          <Grid container spacing={3}>
            <Grid size={{ xs: 12, md: 6 }}>
              <Stack gap={1}>
                <Stack
                  direction="row"
                  alignItems="center"
                  justifyContent="space-between"
                  flexWrap="wrap"
                  gap={1}
                >
                  <Link href={DOCS_URL} target="_blank" rel="noopener">
                    {Messages.editor.docs}
                  </Link>
                  <Stack direction="row" gap={1}>
                    {!isEdit && (
                      <Tooltip
                        title={
                          yaml.trim()
                            ? Messages.editor.insertExampleDisabled
                            : ''
                        }
                      >
                        <span>
                          <Button
                            size="small"
                            startIcon={<PostAddOutlinedIcon />}
                            disabled={!!yaml.trim()}
                            data-testid="template-editor-insert-example"
                            onClick={() => changeYaml(EXAMPLE_TEMPLATE_YAML)}
                          >
                            {Messages.editor.insertExample}
                          </Button>
                        </span>
                      </Tooltip>
                    )}
                    <Button
                      size="small"
                      startIcon={<UploadFileOutlinedIcon />}
                      data-testid="template-editor-upload"
                      onClick={() => fileInputRef.current?.click()}
                    >
                      {Messages.editor.upload}
                    </Button>
                    <input
                      ref={fileInputRef}
                      type="file"
                      accept=".yml,.yaml"
                      hidden
                      data-testid="template-editor-file-input"
                      onChange={(event) => {
                        const file = event.target.files?.[0];
                        event.target.value = '';
                        loadFile(file);
                      }}
                    />
                  </Stack>
                </Stack>
                <Box
                  data-testid="template-editor-drop-zone"
                  onDragOver={(event) => {
                    event.preventDefault();
                    setDragging(true);
                  }}
                  onDragLeave={() => setDragging(false)}
                  onDrop={handleDrop}
                  sx={{
                    position: 'relative',
                    borderRadius: 1,
                    outline: dragging ? '2px dashed' : 'none',
                    outlineColor: 'primary.main',
                  }}
                >
                  <TextField
                    fullWidth
                    multiline
                    label={Messages.editor.label}
                    placeholder={Messages.editor.placeholder}
                    value={yaml}
                    onChange={(event) => changeYaml(event.target.value)}
                    helperText={
                      isEdit && nameLockHint ? Messages.editor.nameLocked : ' '
                    }
                    sx={{
                      '& .MuiInputBase-root': {
                        minHeight: EDITOR_MIN_HEIGHT,
                        alignItems: 'flex-start',
                      },
                      '& textarea': { outline: 'none' },
                    }}
                    slotProps={{
                      input: { inputComponent: ScriptEditorInput },
                      htmlInput: {
                        language: 'yaml',
                        lineNumbers: true,
                        'data-testid': 'template-editor-yaml',
                      },
                    }}
                  />
                  {dragging && (
                    <Typography
                      variant="body2"
                      sx={{
                        position: 'absolute',
                        inset: 0,
                        display: 'flex',
                        alignItems: 'center',
                        justifyContent: 'center',
                        bgcolor: 'action.hover',
                        pointerEvents: 'none',
                      }}
                    >
                      {Messages.editor.drop}
                    </Typography>
                  )}
                </Box>
              </Stack>
            </Grid>
            <Grid size={{ xs: 12, md: 6 }}>
              <Stack gap={2} data-testid="template-editor-preview">
                <Typography variant="subtitle1">
                  {Messages.preview.title}
                </Typography>
                {dryRun.isChecking && yaml.trim() && (
                  <LinearProgress aria-label={Messages.preview.checking} />
                )}
                {isEdit && (
                  <Stack
                    direction="row"
                    gap={1}
                    alignItems="center"
                    flexWrap="wrap"
                    data-testid="template-editor-changes"
                  >
                    <Typography variant="body2" color="text.secondary">
                      {`${Messages.changes.title}:`}
                    </Typography>
                    {changes.length ? (
                      changes.map((change) => (
                        <Chip key={change} size="small" label={change} />
                      ))
                    ) : (
                      <Typography variant="body2" color="text.secondary">
                        {Messages.changes.none}
                      </Typography>
                    )}
                  </Stack>
                )}
                {!yaml.trim() ? (
                  <Typography variant="body2" color="text.secondary">
                    {Messages.preview.empty}
                  </Typography>
                ) : dryRunError ? (
                  <Alert
                    severity="error"
                    data-testid="template-editor-dry-run-error"
                    sx={{ whiteSpace: 'pre-wrap' }}
                  >
                    {dryRunError}
                  </Alert>
                ) : (
                  preview?.map((item) => (
                    <PreviewCard key={item.name} template={item} />
                  ))
                )}
              </Stack>
            </Grid>
          </Grid>
          {saveError && (
            <Alert
              severity="error"
              sx={{ mt: 2 }}
              data-testid="template-editor-save-error"
            >
              {saveError}
            </Alert>
          )}
        </DialogContent>
        <DialogActions>
          {changes.length > 0 && (
            <Typography
              variant="body2"
              color="text.secondary"
              sx={{ mr: 'auto', pl: 2 }}
              data-testid="template-editor-unsaved-count"
            >
              {Messages.changes.count(changes.length)}
            </Typography>
          )}
          <Button
            variant="text"
            data-testid="template-editor-cancel"
            onClick={requestClose}
          >
            {Messages.actions.cancel}
          </Button>
          <Button
            variant="contained"
            data-testid="template-editor-submit"
            disabled={!canSave}
            onClick={save}
          >
            {isEdit ? Messages.actions.save : Messages.actions.add}
          </Button>
        </DialogActions>
      </Dialog>
      <Dialog
        open={confirmDiscard}
        onClose={() => setConfirmDiscard(false)}
        maxWidth="xs"
        data-testid="template-editor-discard-dialog"
      >
        <DialogTitle onClose={() => setConfirmDiscard(false)}>
          {Messages.discard.title}
        </DialogTitle>
        <DialogContent>
          <DialogContentText>{Messages.discard.content}</DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button
            variant="text"
            data-testid="template-editor-keep-editing"
            onClick={() => setConfirmDiscard(false)}
          >
            {Messages.discard.keep}
          </Button>
          <Button
            variant="contained"
            color="error"
            data-testid="template-editor-discard"
            onClick={() => {
              setConfirmDiscard(false);
              onClose();
            }}
          >
            {Messages.discard.confirm}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
};

export default TemplateEditorDialog;
