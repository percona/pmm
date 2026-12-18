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

import { useState } from 'react';
import { Link as RouterLink } from 'react-router-dom';
import Button from '@mui/material/Button';
import InputAdornment from '@mui/material/InputAdornment';
import ListItemIcon from '@mui/material/ListItemIcon';
import ListItemText from '@mui/material/ListItemText';
import MenuItem from '@mui/material/MenuItem';
import MenuList from '@mui/material/MenuList';
import Popover from '@mui/material/Popover';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import CheckIcon from '@mui/icons-material/Check';
import SearchIcon from '@mui/icons-material/Search';
import UnfoldMoreIcon from '@mui/icons-material/UnfoldMore';
import { ClusterHealthIcon } from '../../../fleet-clusters-tab/components/cluster-health-icon';
import type { OmClusterHealth } from '../../../types';

export interface SwitcherOption {
  id: string;
  label: string;
  secondary?: string;
  health: OmClusterHealth;
  to: string;
}

/** A breadcrumb button that opens a searchable list of pages to switch to. */
export const Switcher = ({
  current,
  options,
  copy,
  testId,
}: {
  current: SwitcherOption;
  options: SwitcherOption[];
  copy: { open: string; search: string; empty: string };
  testId: string;
}) => {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const [query, setQuery] = useState('');
  const open = anchor !== null;
  const needle = query.trim().toLowerCase();
  const matches = needle
    ? options.filter((option) => option.label.toLowerCase().includes(needle))
    : options;

  const close = () => {
    setAnchor(null);
    setQuery('');
  };

  return (
    <>
      <Button
        variant="outlined"
        color="inherit"
        size="small"
        endIcon={<UnfoldMoreIcon fontSize="small" />}
        aria-label={copy.open}
        aria-haspopup="dialog"
        onClick={(event) => setAnchor(event.currentTarget)}
        sx={{ fontWeight: 600, textTransform: 'none' }}
        data-testid={testId}
      >
        {current.label}
      </Button>
      <Popover
        open={open}
        anchorEl={anchor}
        onClose={close}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'left' }}
        slotProps={{ paper: { sx: { width: 320, mt: 0.5 } } }}
      >
        <TextField
          autoFocus
          fullWidth
          size="small"
          placeholder={copy.search}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          sx={{ p: 1 }}
          slotProps={{
            htmlInput: { 'aria-label': copy.search },
            input: {
              startAdornment: (
                <InputAdornment position="start">
                  <SearchIcon fontSize="small" />
                </InputAdornment>
              ),
            },
          }}
        />
        {open && matches.length > 0 && (
          <MenuList
            dense
            sx={{ maxHeight: 360, overflowY: 'auto', overflowX: 'hidden' }}
          >
            {matches.map((option) => (
              <MenuItem
                key={option.id}
                component={RouterLink}
                to={option.to}
                selected={option.id === current.id}
                onClick={close}
                sx={{ whiteSpace: 'normal' }}
              >
                <ListItemIcon>
                  <ClusterHealthIcon health={option.health} labelled />
                </ListItemIcon>
                <ListItemText
                  primary={option.label}
                  secondary={option.secondary}
                />
                {option.id === current.id && (
                  <CheckIcon fontSize="small" color="primary" />
                )}
              </MenuItem>
            ))}
          </MenuList>
        )}
        {open && !matches.length && (
          <Typography
            variant="body2"
            color="text.secondary"
            sx={{ px: 2, pb: 2 }}
          >
            {copy.empty}
          </Typography>
        )}
      </Popover>
    </>
  );
};
