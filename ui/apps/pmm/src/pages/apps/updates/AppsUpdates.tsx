import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { EmptyState } from '@percona/peak-ui';
import type { FC } from 'react';
import { AppsTabsPage } from '../Apps';
import { useAppsCatalog } from '../Apps.context';
import { Messages } from '../Apps.messages';
import { AppIcon } from '../components/AppIcon';
import { useAppActions } from '../useAppActions';

export const AppsUpdates: FC = () => {
  const { apps } = useAppsCatalog();
  const { update, open } = useAppActions();
  const pending = apps.filter((app) => app.update);

  return (
    <AppsTabsPage>
      {pending.length ? (
        <Stack gap={1.5}>
          <Stack
            direction="row"
            alignItems="center"
            justifyContent="space-between"
            gap={2}
          >
            <div>
              <Typography variant="h5" component="h2">
                {Messages.updates.title(pending.length)}
              </Typography>
              <Typography variant="body2" color="text.secondary">
                {Messages.updates.subtitle}
              </Typography>
            </div>
            <Button variant="contained" onClick={() => pending.forEach(update)}>
              {Messages.actions.updateAll}
            </Button>
          </Stack>
          <Card>
            {pending.map((app, index) => {
              const latest = app.releases.find(
                (item) => item.version === app.update
              );

              return (
                <Stack
                  key={app.slug}
                  direction={{ xs: 'column', sm: 'row' }}
                  gap={2}
                  sx={{
                    p: 2.5,
                    borderTop: index ? 1 : 0,
                    borderColor: 'divider',
                  }}
                >
                  <AppIcon app={app} />
                  <Box sx={{ flex: 1, minWidth: 0 }}>
                    <Stack direction="row" gap={1.25} alignItems="baseline">
                      <Typography variant="body1" fontWeight={600}>
                        {app.name}
                      </Typography>
                      <Typography
                        variant="body2"
                        color="text.secondary"
                        sx={{ fontFamily: 'monospace' }}
                      >
                        {Messages.updates.from(
                          app.version,
                          latest?.version ?? ''
                        )}
                      </Typography>
                    </Stack>
                    {latest && (
                      <>
                        <Typography variant="caption" color="text.secondary">
                          {Messages.detail.released(latest.date)}
                        </Typography>
                        <Box
                          component="ul"
                          sx={{
                            m: 0,
                            mt: 1,
                            pl: 2.25,
                            color: 'text.secondary',
                          }}
                        >
                          {latest.notes.map((note) => (
                            <Typography
                              component="li"
                              variant="body2"
                              key={note}
                            >
                              {note}
                            </Typography>
                          ))}
                        </Box>
                      </>
                    )}
                  </Box>
                  <Stack direction="row" gap={1} alignItems="flex-start">
                    <Button variant="text" onClick={() => open(app)}>
                      {Messages.actions.view}
                    </Button>
                    <Button variant="outlined" onClick={() => update(app)}>
                      {Messages.actions.update}
                    </Button>
                  </Stack>
                </Stack>
              );
            })}
          </Card>
        </Stack>
      ) : (
        <EmptyState
          illustration="radar"
          title={Messages.updates.none}
          description={Messages.updates.noneDescription}
        />
      )}
    </AppsTabsPage>
  );
};
