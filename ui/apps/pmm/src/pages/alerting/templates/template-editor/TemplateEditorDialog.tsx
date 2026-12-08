import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type FC,
  type ReactNode,
} from 'react';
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
import DescriptionOutlinedIcon from '@mui/icons-material/DescriptionOutlined';
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';
import PostAddOutlinedIcon from '@mui/icons-material/PostAddOutlined';
import UploadFileOutlinedIcon from '@mui/icons-material/UploadFileOutlined';
import { Dialog, DialogTitle } from '@percona/peak-ui';
import { enqueueSnackbar } from 'notistack';
import { ScriptEditorInput, type LineMarks } from 'components/script-editor';
import {
  useCreateTemplate,
  useTemplateDryRun,
  useUpdateTemplate,
} from 'hooks/api/useAlertTemplates';
import type { Template } from 'types/alert-templates.types';
import {
  beautifyUnit,
  formatPendingPeriod,
  isDynamicTemplate,
  toSeverityLabel,
} from 'utils/alert-templates.utils';
import { PMM_DOCS_ALERT_TEMPLATES_URL } from 'lib/constants';
import { getApiErrorMessage } from 'utils/api.utils';
import { readFileAsText } from 'utils/file.utils';
import { AlertSeverity } from '../../status/alert-severity';
import { CategoryLabel } from '../components/category-label';
import { Messages } from './TemplateEditorDialog.messages';
import { TemplateEditorMode } from './TemplateEditorDialog.types';
import {
  EXAMPLE_TEMPLATE_YAML,
  getChangedLines,
  getTemplateName,
  getTemplateNameLine,
  getYamlSyntaxError,
  listTemplateChanges,
} from './TemplateEditorDialog.utils';

const EDITOR_MIN_HEIGHT = 420;

interface Props {
  open: boolean;
  mode: TemplateEditorMode;
  // YAML the editor starts with; empty for a new template.
  initialYaml: string;
  // The stored template being edited or duplicated.
  template?: Template;
  onClose: () => void;
}

const PreviewRow: FC<{ label: string; children: ReactNode }> = ({
  label,
  children,
}) => (
  <>
    <Typography variant="body2" color="text.secondary">
      {label}
    </Typography>
    <Box sx={{ fontSize: 14, minWidth: 0, overflowWrap: 'anywhere' }}>
      {children}
    </Box>
  </>
);

// What the server would store, in brief.
const PreviewFields: FC<{ template: Template; highlightName?: boolean }> = ({
  template,
  highlightName,
}) => (
  <Box
    data-testid="template-editor-preview-fields"
    sx={{
      display: 'grid',
      gridTemplateColumns: '96px minmax(0, 1fr)',
      gap: '8px 16px',
      alignItems: 'baseline',
    }}
  >
    <PreviewRow label={Messages.preview.fields.name}>
      <Typography
        component="span"
        fontFamily="Roboto Mono, monospace"
        fontSize={13}
        color={highlightName ? 'success.main' : undefined}
      >
        {template.name}
      </Typography>
    </PreviewRow>
    <PreviewRow label={Messages.preview.fields.summary}>
      {template.summary}
    </PreviewRow>
    <PreviewRow label={Messages.preview.fields.category}>
      <CategoryLabel category={template.category} />
    </PreviewRow>
    <PreviewRow label={Messages.preview.fields.severity}>
      <AlertSeverity severity={toSeverityLabel(template.severity)} />
    </PreviewRow>
    <PreviewRow label={Messages.preview.fields.pending}>
      {formatPendingPeriod(template.for) || '—'}
    </PreviewRow>
    <PreviewRow label={Messages.preview.fields.params}>
      {template.params.length
        ? template.params.map((param) => {
            const unit = beautifyUnit(param.unit);
            const { min, max } = param.float ?? {};
            return (
              <div key={param.name}>
                {Messages.preview.param(
                  param.name,
                  param.float?.default !== undefined
                    ? `${param.float.default}${unit}`
                    : '',
                  min !== undefined && max !== undefined
                    ? `${min}–${max}${unit}`
                    : ''
                )}
              </div>
            );
          })
        : '—'}
      {isDynamicTemplate(template) && (
        <Chip
          size="small"
          color="info"
          label={Messages.preview.dynamic}
          sx={{ mt: 0.75 }}
        />
      )}
    </PreviewRow>
  </Box>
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

  // Parsed in the browser first: a syntax error shows at once and skips the server check.
  const syntaxError = useMemo(
    () => (yaml.trim() ? getYamlSyntaxError(yaml) : undefined),
    [yaml]
  );
  const dryRun = useTemplateDryRun({
    yaml: open ? yaml : '',
    name: isEdit ? template?.name : undefined,
    enabled: !syntaxError,
  });
  // Duplicate marks what it rewrote in the source; edit marks what changed since opening.
  const lineMarks = useMemo<LineMarks>(() => {
    const marks: LineMarks = {};
    const baseline = isEdit
      ? initialYaml
      : mode === TemplateEditorMode.DUPLICATE
        ? template?.yaml
        : undefined;
    if (baseline) {
      getChangedLines(baseline, yaml).forEach((line) => {
        marks[line] = 'changed';
      });
    }
    const nameLine = isEdit ? getTemplateNameLine(yaml) : undefined;
    if (nameLine) {
      marks[nameLine] = 'locked';
    }
    if (syntaxError) {
      marks[syntaxError.line] = 'error';
    }
    return marks;
  }, [isEdit, mode, initialYaml, template?.yaml, yaml, syntaxError]);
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
  const hasProblem = !!syntaxError || !!dryRunError;
  const canSave =
    !syntaxError &&
    !!preview?.length &&
    !dryRun.isChecking &&
    !dryRun.error &&
    !isSaving &&
    (!isEdit || dirty);

  const changeYaml = (next: string) => {
    // A stored template keeps its name, so edits that change the name line are refused.
    const nextName = getTemplateName(next);
    if (isEdit && nextName !== undefined && nextName !== template?.name) {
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

  // Stays open while saving, so a refused save can still show its error.
  const requestClose = () => {
    if (isSaving) {
      return;
    }
    if (dirty) {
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

  const isDuplicate = mode === TemplateEditorMode.DUPLICATE;
  const referenceLink = (
    <Link href={PMM_DOCS_ALERT_TEMPLATES_URL} target="_blank" rel="noopener">
      {Messages.subtitle.reference}
    </Link>
  );
  const subtitle = isEdit ? (
    <>
      <Typography component="span" variant="body2" fontWeight={500}>
        {template?.summary || template?.name}
      </Typography>
      {' · '}
      {referenceLink}
    </>
  ) : isDuplicate ? (
    Messages.subtitle.duplicate(template?.summary || template?.name || '')
  ) : (
    <>
      {`${Messages.subtitle.create} `}
      {referenceLink}
    </>
  );
  const primaryLabel = isEdit
    ? Messages.actions.save
    : isDuplicate
      ? Messages.actions.addCopy
      : Messages.actions.add;
  const fileName =
    isEdit && template ? `${template.name}.yaml` : Messages.editor.fileName;
  const fileInput = (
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
  );

  return (
    <>
      <Dialog
        data-testid="template-editor-dialog"
        open={open}
        onClose={requestClose}
        maxWidth="lg"
        fullWidth
        loading={isSaving}
        // A fixed height keeps the title and buttons in view; the editor and the preview scroll inside.
        slotProps={{ paper: { sx: { height: 'calc(100% - 64px)' } } }}
      >
        <DialogTitle onClose={requestClose}>
          {Messages.title[mode]}
          <Typography
            variant="body2"
            color="text.secondary"
            mt={0.5}
            data-testid="template-editor-subtitle"
          >
            {subtitle}
          </Typography>
        </DialogTitle>
        <DialogContent
          sx={{
            display: 'flex',
            flexDirection: 'column',
            overflow: { md: 'hidden' },
          }}
        >
          <Grid
            container
            spacing={3}
            sx={{ flex: { md: 1 }, minHeight: { md: 0 } }}
          >
            <Grid size={{ xs: 12, md: 8 }} sx={{ height: { md: '100%' } }}>
              <Stack
                gap={1.5}
                data-testid="template-editor-editor"
                sx={{ height: { md: '100%' } }}
              >
                {fileInput}
                {isEdit && (
                  <Alert
                    severity="info"
                    icon={<LockOutlinedIcon fontSize="inherit" />}
                    data-testid="template-editor-name-locked"
                    sx={
                      nameLockHint
                        ? { outline: '2px solid', outlineColor: 'info.main' }
                        : undefined
                    }
                  >
                    {Messages.editor.nameLocked}
                  </Alert>
                )}
                <Paper
                  variant="outlined"
                  sx={{
                    overflow: 'hidden',
                    display: 'flex',
                    flexDirection: 'column',
                    flex: { md: 1 },
                    minHeight: { md: 0 },
                  }}
                >
                  <Stack
                    direction="row"
                    alignItems="center"
                    gap={1}
                    sx={{
                      px: 1.5,
                      py: 0.5,
                      borderBottom: 1,
                      borderColor: 'divider',
                      color: 'text.secondary',
                    }}
                  >
                    <DescriptionOutlinedIcon sx={{ fontSize: 16 }} />
                    <Typography
                      variant="body2"
                      fontFamily="Roboto Mono, monospace"
                      flex={1}
                      noWrap
                    >
                      {fileName}
                    </Typography>
                    {mode === TemplateEditorMode.CREATE && (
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
                  </Stack>
                  <TextField
                    fullWidth
                    multiline
                    aria-label={fileName}
                    placeholder={Messages.editor.placeholder}
                    value={yaml}
                    onChange={(event) => changeYaml(event.target.value)}
                    sx={{
                      flex: { md: 1 },
                      minHeight: { md: 0 },
                      '& .MuiInputBase-root': {
                        minHeight: { xs: EDITOR_MIN_HEIGHT, md: 0 },
                        flex: { md: 1 },
                        alignItems: 'flex-start',
                        borderRadius: 0,
                      },
                      '& fieldset': { border: 'none' },
                      '& textarea': { outline: 'none' },
                    }}
                    slotProps={{
                      input: { inputComponent: ScriptEditorInput },
                      htmlInput: {
                        language: 'yaml',
                        lineNumbers: true,
                        lineMarks,
                        'data-testid': 'template-editor-yaml',
                      },
                    }}
                  />
                </Paper>
              </Stack>
            </Grid>
            <Grid size={{ xs: 12, md: 4 }} sx={{ height: { md: '100%' } }}>
              <Paper
                variant="outlined"
                sx={{
                  p: 2,
                  bgcolor: 'action.hover',
                  maxHeight: { md: '100%' },
                  overflow: 'auto',
                }}
                data-testid="template-editor-preview"
              >
                <Stack gap={1.5}>
                  <Typography
                    variant="overline"
                    color="text.secondary"
                    lineHeight={1.4}
                  >
                    {hasProblem
                      ? Messages.preview.validationTitle
                      : isEdit
                        ? Messages.preview.changesTitle
                        : Messages.preview.title}
                  </Typography>
                  {dryRun.isChecking && yaml.trim() && (
                    <LinearProgress aria-label={Messages.preview.checking} />
                  )}
                  {!yaml.trim() ? (
                    <Typography variant="body2" color="text.secondary">
                      {Messages.preview.empty}
                    </Typography>
                  ) : syntaxError ? (
                    <Alert
                      severity="error"
                      data-testid="template-editor-syntax-error"
                    >
                      <Typography variant="body2" fontWeight={500} mb={0.5}>
                        {Messages.syntax.title(
                          syntaxError.line,
                          syntaxError.column
                        )}
                      </Typography>
                      {syntaxError.message}
                    </Alert>
                  ) : dryRunError ? (
                    <Alert
                      severity="error"
                      data-testid="template-editor-dry-run-error"
                      sx={{ whiteSpace: 'pre-wrap' }}
                    >
                      <Typography variant="body2" fontWeight={500} mb={0.5}>
                        {Messages.preview.invalid}
                      </Typography>
                      {dryRunError}
                    </Alert>
                  ) : preview?.length ? (
                    <>
                      <Alert severity="success">{Messages.preview.valid}</Alert>
                      {isEdit ? (
                        <Stack gap={1.5} data-testid="template-editor-changes">
                          {changes.length ? (
                            <Stack
                              gap={0.75}
                              component="ul"
                              sx={{ m: 0, p: 0 }}
                            >
                              {changes.map(({ label, before, after }) => (
                                <Typography
                                  key={label}
                                  component="li"
                                  variant="body2"
                                  sx={{ listStyle: 'none' }}
                                >
                                  <Typography
                                    component="span"
                                    variant="body2"
                                    fontWeight={500}
                                  >
                                    {label}
                                  </Typography>
                                  {before !== undefined &&
                                    after !== undefined && (
                                      <>
                                        {': '}
                                        <Typography
                                          component="s"
                                          variant="body2"
                                          color="text.secondary"
                                        >
                                          {before}
                                        </Typography>
                                        {' → '}
                                        <Typography
                                          component="span"
                                          variant="body2"
                                          color="success.main"
                                        >
                                          {after}
                                        </Typography>
                                      </>
                                    )}
                                </Typography>
                              ))}
                            </Stack>
                          ) : (
                            <Typography variant="body2" color="text.secondary">
                              {Messages.changes.noChanges}
                            </Typography>
                          )}
                          <Typography variant="body2" color="text.secondary">
                            {Messages.preview.editNote}
                          </Typography>
                        </Stack>
                      ) : (
                        preview.map((item) => (
                          <PreviewFields
                            key={item.name}
                            template={item}
                            highlightName={isDuplicate}
                          />
                        ))
                      )}
                    </>
                  ) : null}
                </Stack>
              </Paper>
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
        <DialogActions sx={{ borderTop: 1, borderColor: 'divider', pt: 1 }}>
          {hasProblem ? (
            <Stack
              direction="row"
              alignItems="center"
              gap={0.5}
              sx={{ mr: 'auto', pl: 2, color: 'error.main' }}
              data-testid="template-editor-fix-note"
            >
              <ErrorOutlineIcon fontSize="small" />
              <Typography variant="body2">{Messages.footer.fix}</Typography>
            </Stack>
          ) : (
            changes.length > 0 && (
              <Stack
                direction="row"
                alignItems="center"
                gap={0.75}
                sx={{ mr: 'auto', pl: 2 }}
              >
                <Box
                  sx={{
                    width: 8,
                    height: 8,
                    borderRadius: '50%',
                    bgcolor: 'warning.main',
                  }}
                />
                <Typography
                  variant="body2"
                  color="text.secondary"
                  data-testid="template-editor-unsaved-count"
                >
                  {Messages.changes.count(changes.length)}
                </Typography>
              </Stack>
            )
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
            {primaryLabel}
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
