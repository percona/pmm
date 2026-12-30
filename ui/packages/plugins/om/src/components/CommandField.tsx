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

import { IconButton, InputAdornment, TextField } from '@mui/material';
import CheckIcon from '@mui/icons-material/Check';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import { useCopyToClipboard } from '@pmm-extensions/framework';

/** A command to run by hand, read-only, with a button that copies it. */
export const CommandField = ({ command }: { command: string }) => {
  const clipboard = useCopyToClipboard();
  const label = clipboard.copied ? 'Copied' : 'Copy command';
  return (
    <TextField
      value={command}
      multiline
      fullWidth
      size="small"
      sx={{
        '& .MuiInputBase-root, & .MuiInputAdornment-root': { color: 'inherit' },
      }}
      slotProps={{
        htmlInput: {
          readOnly: true,
          sx: { fontFamily: 'monospace', fontSize: '0.8rem' },
        },
        input: {
          endAdornment: (
            <InputAdornment position="end">
              <IconButton
                color="inherit"
                edge="end"
                size="small"
                aria-label={label}
                title={label}
                onClick={() => void clipboard.copy(command)}
              >
                {clipboard.copied ? (
                  <CheckIcon color="success" />
                ) : (
                  <ContentCopyIcon />
                )}
              </IconButton>
            </InputAdornment>
          ),
        },
      }}
    />
  );
};
