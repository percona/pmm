import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import FormControlLabel from '@mui/material/FormControlLabel';
import InputAdornment from '@mui/material/InputAdornment';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import SearchOutlined from '@mui/icons-material/SearchOutlined';
import { alpha } from '@mui/material/styles';
import { Chip, EmptyState } from '@percona/peak-ui';
import { type FC, useMemo, useState } from 'react';
import { AppsTabsPage } from '../Apps';
import { useAppsCatalog } from '../Apps.context';
import {
  type AppSource,
  CATEGORIES,
  type CatalogApp,
  DATABASES,
  FEATURED_SLUG,
} from '../Apps.data';
import { Messages } from '../Apps.messages';
import { AppCard } from '../components/AppCard';
import { useAppActions } from '../useAppActions';
import { FeaturedApp } from './FeaturedApp';

const ALL = 'all';
const GROUPS: AppSource[] = ['included', 'percona', 'community'];

export const AppsDiscover: FC = () => {
  const { apps, find } = useAppsCatalog();
  const { open, requestEnable, dialog } = useAppActions();
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState(ALL);
  const [database, setDatabase] = useState(ALL);
  const [community, setCommunity] = useState(false);
  const featured = find(FEATURED_SLUG);
  const filtering = !!query || category !== ALL || database !== ALL;

  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();

    return apps.filter(
      (app) =>
        (category === ALL || app.category === category) &&
        (database === ALL || app.databases.includes(database as never)) &&
        (!needle ||
          `${app.name} ${app.summary} ${app.category}`
            .toLowerCase()
            .includes(needle))
    );
  }, [apps, query, category, database]);

  const groups = GROUPS.filter(
    (source) => source !== 'community' || community
  ).map((source) => ({
    source,
    apps: visible.filter((app) => app.source === source),
  }));
  const empty = groups.every((group) => !group.apps.length);

  const clear = () => {
    setQuery('');
    setCategory(ALL);
    setDatabase(ALL);
  };

  return (
    <AppsTabsPage>
      {featured && !filtering && (
        <FeaturedApp app={featured} onOpen={open} onEnable={requestEnable} />
      )}
      <Stack gap={1.5}>
        <Stack
          direction={{ xs: 'column', md: 'row' }}
          gap={1.5}
          alignItems={{ md: 'center' }}
        >
          <TextField
            size="small"
            placeholder={Messages.filters.search}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            sx={{ width: { md: 320 } }}
            slotProps={{
              htmlInput: { 'aria-label': Messages.filters.search },
              input: {
                startAdornment: (
                  <InputAdornment position="start">
                    <SearchOutlined fontSize="small" />
                  </InputAdornment>
                ),
              },
            }}
          />
          <TextField
            select
            size="small"
            value={database}
            onChange={(event) => setDatabase(event.target.value)}
            sx={{ width: { md: 180 } }}
            slotProps={{
              htmlInput: { 'aria-label': Messages.filters.database },
            }}
          >
            <MenuItem value={ALL}>{Messages.filters.allDatabases}</MenuItem>
            {DATABASES.map((db) => (
              <MenuItem key={db} value={db}>
                {db}
              </MenuItem>
            ))}
          </TextField>
          <Box sx={{ flex: 1 }} />
          <FormControlLabel
            control={
              <Switch
                size="small"
                checked={community}
                onChange={(_, checked) => setCommunity(checked)}
              />
            }
            label={
              <Typography variant="body2" color="text.secondary">
                {Messages.filters.community}
              </Typography>
            }
          />
        </Stack>
        <Stack direction="row" gap={0.75} flexWrap="wrap">
          {[ALL, ...CATEGORIES].map((item) => (
            <Chip
              key={item}
              clickable
              label={item === ALL ? Messages.filters.allCategories : item}
              variant="outlined"
              onClick={() => setCategory(item)}
              sx={(theme) => ({
                height: 30,
                fontWeight: 500,
                borderColor: 'divider',
                color: 'text.secondary',
                ...(category === item && {
                  color: 'primary.main',
                  borderColor: alpha(theme.palette.primary.main, 0.35),
                  bgcolor: alpha(theme.palette.primary.main, 0.08),
                }),
              })}
            />
          ))}
        </Stack>
      </Stack>
      {groups.map(({ source, apps: list }) =>
        list.length ? (
          <AppGroup
            key={source}
            source={source}
            apps={list}
            onOpen={open}
            onEnable={requestEnable}
          />
        ) : null
      )}
      {empty && (
        <EmptyState
          illustration="nothing-found"
          title={Messages.empty.title}
          description={Messages.empty.description}
          actions={
            <Button variant="outlined" onClick={clear}>
              {Messages.filters.clear}
            </Button>
          }
        />
      )}
      {dialog}
    </AppsTabsPage>
  );
};

interface AppGroupProps {
  source: AppSource;
  apps: CatalogApp[];
  onOpen: (app: CatalogApp) => void;
  onEnable: (app: CatalogApp) => void;
}

const AppGroup: FC<AppGroupProps> = ({ source, apps, onOpen, onEnable }) => (
  <Stack component="section" gap={1.5}>
    <Stack direction="row" alignItems="baseline" gap={1.25} flexWrap="wrap">
      <Typography variant="h5" component="h2">
        {Messages.groups[source].title}
      </Typography>
      <Typography variant="body2" color="text.secondary">
        {Messages.groups[source].subtitle}
      </Typography>
    </Stack>
    <Box
      sx={{
        display: 'grid',
        gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))',
        gap: 1.5,
      }}
    >
      {apps.map((app) => (
        <AppCard key={app.slug} app={app} onOpen={onOpen} onEnable={onEnable} />
      ))}
    </Box>
  </Stack>
);
