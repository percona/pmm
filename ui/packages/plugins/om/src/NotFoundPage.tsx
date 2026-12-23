/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { Button, Stack, Typography } from '@mui/material';
import ArrowBack from '@mui/icons-material/ArrowBack';
import { NothingFoundIllustration } from '@percona/peak-ui';
import { Link as RouterLink, useNavigate } from 'react-router-dom';

// Same as the shell's not-found page, so an unknown address reads the same everywhere.
const PMM_HOME_URL = '/graph/d/pmm-home';

const Messages = {
  title: 'Page not found',
  description:
    'The link or bookmark you used may be out of date. Use the sidebar to find what you need.',
  goHome: 'Go to Home page',
  goBack: 'Go back',
};

/** The page for an address under Operations that no route answers. */
export const NotFoundPage = () => {
  const navigate = useNavigate();
  // Index 0 means the user landed here directly, so there is nothing to go back to.
  const canGoBack = (window.history.state?.idx ?? 0) > 0;

  return (
    <Stack
      sx={{ flex: 1, alignItems: 'center', justifyContent: 'center' }}
      data-testid="not-found-page"
    >
      <Stack
        gap={3}
        sx={{
          p: 2,
          width: '100%',
          maxWidth: 480,
          alignItems: 'center',
          textAlign: 'center',
        }}
      >
        <NothingFoundIllustration
          color="primary"
          aria-hidden
          sx={{ height: 160, width: 160, mb: -3 }}
        />
        <Stack gap={1}>
          <Typography variant="h3" component="h1">
            {Messages.title}
          </Typography>
          <Typography variant="body1" color="text.secondary">
            {Messages.description}
          </Typography>
        </Stack>
        <Stack
          direction={{ xs: 'column', sm: 'row-reverse' }}
          gap={1}
          sx={{ width: { xs: '100%', sm: 'auto' } }}
        >
          <Button
            variant="contained"
            size="large"
            component={RouterLink}
            to={PMM_HOME_URL}
            data-testid="not-found-home-button"
          >
            {Messages.goHome}
          </Button>
          {canGoBack && (
            <Button
              variant="outlined"
              size="large"
              startIcon={<ArrowBack />}
              onClick={() => navigate(-1)}
              data-testid="not-found-back-button"
            >
              {Messages.goBack}
            </Button>
          )}
        </Stack>
      </Stack>
    </Stack>
  );
};
