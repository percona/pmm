import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import Divider from '@mui/material/Divider';
import Link from '@mui/material/Link';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import ArrowBackRounded from '@mui/icons-material/ArrowBackRounded';
import CheckRounded from '@mui/icons-material/CheckRounded';
import DownloadOutlined from '@mui/icons-material/DownloadOutlined';
import OpenInNewRounded from '@mui/icons-material/OpenInNewRounded';
import StarRounded from '@mui/icons-material/StarRounded';
import { Page } from 'components/page';
import { NotFoundPage } from 'pages/not-found';
import { PMM_APPS_PATH } from 'lib/constants';
import { type FC, type ReactNode, useState } from 'react';
import { Link as RouterLink, useParams } from 'react-router-dom';
import { APPS_PAGE_WIDTH } from '../Apps';
import { useAppsCatalog } from '../Apps.context';
import { type CatalogApp, PMM_VERSION, PRIVILEGE_LABELS } from '../Apps.data';
import { Messages } from '../Apps.messages';
import { AppIcon } from '../components/AppIcon';
import { AppStatusChip } from '../components/AppStatusChip';
import { AppTags } from '../components/AppTags';
import { PrivilegeMeter } from '../components/PrivilegeMeter';
import { Publisher } from '../components/Publisher';
import { useAppActions } from '../useAppActions';
import { AppPreview } from './AppPreview';

type DetailTab = keyof typeof Messages.detail.tabs;

const Field: FC<{ label: string; children: ReactNode }> = ({
  label,
  children,
}) => (
  <Stack direction="row" justifyContent="space-between" gap={2}>
    <Typography variant="body2" color="text.secondary">
      {label}
    </Typography>
    <Typography variant="body2" textAlign="right">
      {children}
    </Typography>
  </Stack>
);

const PrimaryAction: FC<{
  app: CatalogApp;
  onOpen: () => void;
  onEnable: () => void;
  onUpdate: () => void;
  onDisable: () => void;
}> = ({ app, onOpen, onEnable, onUpdate, onDisable }) => {
  if (app.state === 'enabled') {
    return (
      <>
        {app.update && (
          <Button variant="outlined" onClick={onUpdate}>
            {Messages.actions.update} to {app.update}
          </Button>
        )}
        <Button variant="text" color="error" onClick={onDisable}>
          {Messages.actions.disable}
        </Button>
        <Button
          variant="contained"
          endIcon={<OpenInNewRounded />}
          onClick={onOpen}
        >
          {Messages.actions.openApp}
        </Button>
      </>
    );
  }

  if (app.state === 'incompatible') {
    return (
      <Button variant="contained" disabled>
        {Messages.status.needs(app.requires)}
      </Button>
    );
  }

  return (
    <Button
      variant="contained"
      startIcon={app.state === 'available' ? <DownloadOutlined /> : undefined}
      onClick={onEnable}
    >
      {app.state === 'available'
        ? Messages.actions.getApp
        : Messages.actions.enable}
    </Button>
  );
};

export const AppDetail: FC = () => {
  const { slug } = useParams();
  const { find } = useAppsCatalog();
  const { requestEnable, disable, update, dialog } = useAppActions();
  const [tab, setTab] = useState<DetailTab>('overview');
  const app = find(slug);

  if (!app) {
    return <NotFoundPage />;
  }

  return (
    <Page
      title={app.name}
      hideTitle
      maxWidth={APPS_PAGE_WIDTH}
      surface="canvas"
    >
      <Stack gap={3}>
        <Link
          component={RouterLink}
          to={PMM_APPS_PATH}
          underline="hover"
          color="text.secondary"
          variant="body2"
          sx={{ display: 'inline-flex', alignItems: 'center', gap: 0.5 }}
        >
          <ArrowBackRounded sx={{ fontSize: 16 }} />
          {Messages.detail.back}
        </Link>
        <Stack
          direction={{ xs: 'column', md: 'row' }}
          gap={2.5}
          alignItems={{ md: 'flex-start' }}
        >
          <AppIcon app={app} size="large" />
          <Stack gap={0.75} sx={{ flex: 1, minWidth: 0 }}>
            <Stack
              direction="row"
              gap={1.5}
              alignItems="center"
              flexWrap="wrap"
            >
              <Typography variant="h3" component="h1">
                {app.name}
              </Typography>
              <AppStatusChip app={app} />
            </Stack>
            <Stack direction="row" gap={2} alignItems="center" flexWrap="wrap">
              <Publisher app={app} />
              <Stack
                direction="row"
                gap={0.25}
                alignItems="center"
                sx={{ color: 'text.secondary' }}
              >
                <StarRounded sx={{ fontSize: 15, color: 'warning.main' }} />
                <Typography variant="caption">
                  {app.rating.toFixed(1)} ·{' '}
                  {Messages.card.installs(app.installs)}
                </Typography>
              </Stack>
            </Stack>
            <Typography variant="body1" color="text.secondary">
              {app.summary}
            </Typography>
            <Box sx={{ mt: 0.5 }}>
              <AppTags app={app} />
            </Box>
          </Stack>
          <Stack direction="row" gap={1} alignItems="center">
            <PrimaryAction
              app={app}
              onOpen={() => undefined}
              onEnable={() => requestEnable(app)}
              onUpdate={() => update(app)}
              onDisable={() => disable(app)}
            />
          </Stack>
        </Stack>
        {app.state === 'incompatible' && (
          <Alert severity="warning">
            {Messages.detail.incompatible(app.requires)}
          </Alert>
        )}
        {app.source === 'community' && (
          <Alert severity="info">{Messages.detail.community}</Alert>
        )}
        <Box
          sx={{
            display: 'grid',
            gridTemplateColumns: { xs: '1fr', md: 'minmax(0, 1fr) 300px' },
            gap: 3,
            alignItems: 'start',
          }}
        >
          <Card>
            <Tabs
              value={tab}
              onChange={(_, value: DetailTab) => setTab(value)}
              sx={{ px: 2, borderBottom: 1, borderColor: 'divider' }}
            >
              {(Object.keys(Messages.detail.tabs) as DetailTab[]).map(
                (value) => (
                  <Tab
                    key={value}
                    value={value}
                    label={Messages.detail.tabs[value]}
                  />
                )
              )}
            </Tabs>
            <Box sx={{ p: 2.5 }}>
              {tab === 'overview' && <Overview app={app} />}
              {tab === 'access' && <Access app={app} />}
              {tab === 'versions' && <Versions app={app} />}
            </Box>
          </Card>
          <Card sx={{ p: 2.5 }}>
            <Typography variant="h6" component="h2" sx={{ mb: 1.5 }}>
              {Messages.detail.details}
            </Typography>
            <Stack gap={1.25}>
              <Field label={Messages.detail.version}>
                <Box component="span" sx={{ fontFamily: 'monospace' }}>
                  {app.version}
                </Box>
              </Field>
              {app.size && (
                <Field label={Messages.detail.size}>{app.size}</Field>
              )}
              <Field label={Messages.detail.category}>{app.category}</Field>
              <Field label={Messages.detail.databases}>
                {app.databases.join(', ')}
              </Field>
              <Field label={Messages.detail.publisher}>{app.publisher}</Field>
              <Field label={Messages.detail.requires}>
                PMM {app.requires ?? PMM_VERSION}+
              </Field>
              <Field label={Messages.detail.installs}>
                {app.installs.toLocaleString()}
              </Field>
            </Stack>
            <Divider sx={{ my: 2 }} />
            <Typography variant="body2" fontWeight={500} sx={{ mb: 1 }}>
              {Messages.detail.access}
            </Typography>
            <PrivilegeMeter privilege={app.privilege} />
          </Card>
        </Box>
      </Stack>
      {dialog}
    </Page>
  );
};

const Overview: FC<{ app: CatalogApp }> = ({ app }) => (
  <Stack gap={2.5}>
    <AppPreview app={app} />
    <div>
      <Typography variant="h6" component="h3" sx={{ mb: 0.75 }}>
        {Messages.detail.about}
      </Typography>
      <Typography variant="body1" sx={{ maxWidth: '70ch' }}>
        {app.description}
      </Typography>
    </div>
    <div>
      <Typography variant="h6" component="h3" sx={{ mb: 1 }}>
        {Messages.detail.adds}
      </Typography>
      <Stack component="ul" gap={1} sx={{ m: 0, p: 0 }}>
        {app.adds.map((item) => (
          <Stack
            component="li"
            key={item}
            direction="row"
            gap={1}
            sx={{ listStyle: 'none' }}
          >
            <CheckRounded fontSize="small" sx={{ color: 'primary.main' }} />
            <Typography variant="body1">{item}</Typography>
          </Stack>
        ))}
      </Stack>
    </div>
  </Stack>
);

const Access: FC<{ app: CatalogApp }> = ({ app }) => (
  <Stack gap={2}>
    <Box sx={{ maxWidth: 420 }}>
      <PrivilegeMeter privilege={app.privilege} />
    </Box>
    <Stack divider={<Divider />}>
      {app.access.map((item) => (
        <Box key={item.title} sx={{ py: 1.5 }}>
          <Typography variant="body1" fontWeight={500}>
            {item.title}
          </Typography>
          <Typography variant="body2" color="text.secondary">
            {item.description}
          </Typography>
        </Box>
      ))}
    </Stack>
    <Typography variant="caption" color="text.secondary">
      {PRIVILEGE_LABELS[app.privilege][1]}
    </Typography>
  </Stack>
);

const Versions: FC<{ app: CatalogApp }> = ({ app }) => (
  <Stack divider={<Divider />}>
    {app.releases.map((item) => (
      <Box key={item.version} sx={{ py: 1.5 }}>
        <Stack direction="row" gap={1.25} alignItems="baseline">
          <Typography
            variant="body1"
            fontWeight={600}
            sx={{ fontFamily: 'monospace' }}
          >
            {item.version}
          </Typography>
          <Typography variant="caption" color="text.secondary">
            {Messages.detail.released(item.date)}
          </Typography>
        </Stack>
        <Box
          component="ul"
          sx={{ m: 0, mt: 0.75, pl: 2.25, color: 'text.secondary' }}
        >
          {item.notes.map((note) => (
            <Typography component="li" variant="body2" key={note}>
              {note}
            </Typography>
          ))}
        </Box>
      </Box>
    ))}
  </Stack>
);
