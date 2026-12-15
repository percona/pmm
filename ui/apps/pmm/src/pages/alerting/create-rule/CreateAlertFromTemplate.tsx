import { FC, useEffect, useRef } from 'react';
import Button from '@mui/material/Button';
import Grid from '@mui/material/Grid';
import Stack from '@mui/material/Stack';
import { zodResolver } from '@hookform/resolvers/zod';
import { FormProvider, Resolver, useForm } from 'react-hook-form';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { enqueueSnackbar } from 'notistack';
import { Page } from 'components/page';
import {
  useAlertTemplates,
  useCreateRuleFromTemplate,
} from 'hooks/api/useAlertTemplates';
import { useRuleFolders } from 'hooks/api/useFolders';
import { Severity } from 'types/alert-templates.types';
import { OrgRole } from 'types/user.types';
import { Messages } from './CreateAlertFromTemplate.messages';
import {
  DEFAULT_PENDING_PERIOD,
  DEFAULT_INTERVAL,
} from './CreateAlertFromTemplate.constants';
import { CreateRuleFormValues } from './CreateAlertFromTemplate.types';
import { buildCreateRuleSchema } from './CreateAlertFromTemplate.schema';
import {
  buildCreateRulePayload,
  getReturnPath,
  getTemplateDefaults,
} from './CreateAlertFromTemplate.utils';
import {
  AdvancedSection,
  DetailsSection,
  FiltersSection,
  FolderGroupSection,
  ParamsSection,
  SectionCard,
  SummaryPanel,
  TemplateSelectSection,
} from './sections';

export const CreateAlertFromTemplate: FC = () => {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const presetTemplate = searchParams.get('template') ?? '';
  const returnPath = getReturnPath(searchParams.get('returnTo'));

  const { data, isLoading } = useAlertTemplates({ reload: true });
  const { data: folders = [], isLoading: loadingFolders } = useRuleFolders();
  const { mutate: createRule, isPending } = useCreateRuleFromTemplate();
  const templates = data?.templates ?? [];

  // Validates against the params of the template the values name.
  const resolver: Resolver<CreateRuleFormValues> = (values, context, options) =>
    zodResolver(
      buildCreateRuleSchema(
        templates.find((template) => template.name === values.template) ?? null
      )
    )(values, context, options);

  const methods = useForm<CreateRuleFormValues>({
    resolver,
    defaultValues: {
      template: presetTemplate,
      name: '',
      severity: Severity.WARNING,
      pendingPeriod: DEFAULT_PENDING_PERIOD,
      folderUid: '',
      group: '',
      interval: DEFAULT_INTERVAL,
      filters: [],
      params: {},
    },
  });

  const { watch, setValue, handleSubmit } = methods;
  const templateName = watch('template');
  const selectedTemplate =
    templates.find((template) => template.name === templateName) ?? null;

  // Seed rule details / params defaults once per template selection.
  const seededFor = useRef<string | null>(null);
  useEffect(() => {
    if (!selectedTemplate || seededFor.current === selectedTemplate.name) {
      return;
    }
    seededFor.current = selectedTemplate.name;
    const defaults = getTemplateDefaults(selectedTemplate);
    (Object.keys(defaults) as (keyof CreateRuleFormValues)[]).forEach((key) => {
      setValue(key, defaults[key] as never, { shouldValidate: false });
    });
  }, [selectedTemplate, setValue]);

  // The API layer shows the server's error, so a refused rule needs no handling here.
  const onSubmit = (values: CreateRuleFormValues) => {
    if (!selectedTemplate) {
      return;
    }
    createRule(buildCreateRulePayload(values, selectedTemplate), {
      onSuccess: () => {
        enqueueSnackbar(Messages.success, { variant: 'success' });
        navigate(returnPath);
      },
    });
  };

  // Brings the first invalid field into view; inputs mark themselves with aria-invalid.
  const onInvalid = () =>
    requestAnimationFrame(() => {
      const field = document.querySelector<HTMLElement>(
        'form [aria-invalid="true"]'
      );
      field?.scrollIntoView({ block: 'center', behavior: 'smooth' });
      field?.focus({ preventScroll: true });
    });

  // Steps are numbered as shown; the threshold step only exists for templates with params.
  const steps = [
    {
      key: 'template',
      title: Messages.sections.template,
      subtitle: Messages.sections.templateSubtitle,
      content: (
        <TemplateSelectSection
          templates={templates}
          selectedTemplate={selectedTemplate}
        />
      ),
    },
    ...(selectedTemplate?.params.length
      ? [
          {
            key: 'params',
            title: Messages.sections.params,
            subtitle: Messages.sections.paramsSubtitle,
            content: <ParamsSection template={selectedTemplate} />,
          },
        ]
      : []),
    {
      key: 'details',
      title: Messages.sections.details,
      content: <DetailsSection />,
    },
    {
      key: 'location',
      title: Messages.sections.location,
      content: (
        <FolderGroupSection folders={folders} loadingFolders={loadingFolders} />
      ),
    },
    {
      key: 'filters',
      title: Messages.sections.filters,
      subtitle: Messages.sections.filtersSubtitle,
      content: <FiltersSection template={selectedTemplate} />,
    },
    ...(selectedTemplate
      ? [
          {
            key: 'advanced',
            title: Messages.sections.advanced,
            subtitle: Messages.sections.advancedSubtitle,
            collapsible: true,
            content: <AdvancedSection template={selectedTemplate} />,
          },
        ]
      : []),
  ];

  return (
    <Page title={Messages.title} roles={[OrgRole.Editor, OrgRole.Admin]}>
      <FormProvider {...methods}>
        <Stack
          component="form"
          noValidate
          onSubmit={handleSubmit(onSubmit, onInvalid)}
          gap={3}
          flex={1}
        >
          <Grid container spacing={3} alignItems="flex-start">
            <Grid size={{ xs: 12, lg: 8 }}>
              <Stack gap={3}>
                {steps.map(({ key, content, ...step }, index) => (
                  <SectionCard
                    key={key}
                    step={index + 1}
                    data-testid={`create-rule-step-${key}`}
                    {...step}
                  >
                    {content}
                  </SectionCard>
                ))}
              </Stack>
            </Grid>
            <Grid size={{ xs: 12, lg: 4 }}>
              <SummaryPanel template={selectedTemplate} folders={folders} />
            </Grid>
          </Grid>
          <Stack
            direction="row"
            gap={2}
            sx={{
              position: 'sticky',
              bottom: 0,
              py: 2,
              mt: 'auto',
              zIndex: 1,
              bgcolor: 'background.paper',
              borderTop: 1,
              borderColor: 'divider',
            }}
          >
            <Button
              type="submit"
              variant="contained"
              data-testid="create-rule-submit"
              disabled={isPending || isLoading || !selectedTemplate}
            >
              {Messages.submit}
            </Button>
            <Button
              type="button"
              variant="text"
              data-testid="create-rule-cancel"
              onClick={() => navigate(returnPath)}
            >
              {Messages.cancel}
            </Button>
          </Stack>
        </Stack>
      </FormProvider>
    </Page>
  );
};

export default CreateAlertFromTemplate;
