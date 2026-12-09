import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Typography from '@mui/material/Typography';
import FileUploadOutlined from '@mui/icons-material/FileUploadOutlined';
import { Page } from 'components/page';
import {
  PMM_APPS_ENABLED_PATH,
  PMM_APPS_PATH,
  PMM_APPS_UPDATES_PATH,
} from 'lib/constants';
import type { FC, ReactNode } from 'react';
import { Outlet, useMatch, useNavigate } from 'react-router-dom';
import { AppsCatalogProvider, useAppsCatalog } from './Apps.context';
import { Messages } from './Apps.messages';

export const APPS_PAGE_WIDTH = 1200;

const Count: FC<{ value: number; active: boolean }> = ({ value, active }) => (
  <Box
    component="span"
    sx={{
      ml: 0.75,
      px: 0.75,
      minWidth: 20,
      borderRadius: 5,
      fontSize: 11,
      lineHeight: '18px',
      fontWeight: 500,
      textAlign: 'center',
      bgcolor: active ? 'primary.main' : 'action.selected',
      color: active ? 'primary.contrastText' : 'text.secondary',
    }}
  >
    {value}
  </Box>
);

const TABS = [
  { value: 'discover', path: PMM_APPS_PATH },
  { value: 'enabled', path: PMM_APPS_ENABLED_PATH },
  { value: 'updates', path: PMM_APPS_UPDATES_PATH },
] as const;

export const AppsTabsPage: FC<{ children: ReactNode }> = ({ children }) => {
  const navigate = useNavigate();
  const { apps } = useAppsCatalog();
  const enabled = useMatch(PMM_APPS_ENABLED_PATH);
  const updates = useMatch(PMM_APPS_UPDATES_PATH);
  const tab = enabled ? 'enabled' : updates ? 'updates' : 'discover';
  const tabPath = TABS.find((item) => item.value === tab)?.path;
  const counts = {
    discover: undefined,
    enabled: apps.filter((app) => app.state === 'enabled').length,
    updates: apps.filter((app) => app.update).length,
  };

  return (
    <Page
      title={Messages.title}
      hideTitle
      maxWidth={APPS_PAGE_WIDTH}
      surface="canvas"
    >
      <Stack gap={3}>
        <Stack
          direction={{ xs: 'column', sm: 'row' }}
          gap={2}
          alignItems={{ sm: 'flex-start' }}
          justifyContent="space-between"
        >
          <div>
            <Typography variant="h2">{Messages.title}</Typography>
            <Typography
              variant="body1"
              color="text.secondary"
              sx={{ mt: 0.5, maxWidth: '64ch' }}
            >
              {Messages.subtitle}
            </Typography>
          </div>
          <Button variant="outlined" startIcon={<FileUploadOutlined />}>
            {Messages.upload}
          </Button>
        </Stack>
        <Tabs
          value={tabPath}
          onChange={(_, path: string) => navigate(path)}
          sx={{ borderBottom: 1, borderColor: 'divider' }}
        >
          {TABS.map(({ value, path }) => (
            <Tab
              key={value}
              value={path}
              data-testid={`apps-tab-${value}`}
              label={
                <span>
                  {Messages.tabs[value]}
                  {counts[value] !== undefined && (
                    <Count value={counts[value]} active={tab === value} />
                  )}
                </span>
              }
            />
          ))}
        </Tabs>
        {children}
      </Stack>
    </Page>
  );
};

export const Apps: FC = () => (
  <AppsCatalogProvider>
    <Outlet />
  </AppsCatalogProvider>
);
