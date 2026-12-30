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

import { useId } from 'react';
import { Box, TextField, Typography } from '@mui/material';

/** The field in which an admin types a phrase to release an action that cannot be undone. */
export const ConfirmPhraseField = ({
  phrase,
  value,
  onChange,
}: {
  phrase: string;
  value: string;
  onChange: (value: string) => void;
}) => {
  const id = useId();
  return (
    <Box>
      <Typography id={id} variant="body2" sx={{ mb: 1 }}>
        Type{' '}
        <Box component="span" sx={{ fontWeight: 700, whiteSpace: 'pre-wrap' }}>
          {phrase}
        </Box>{' '}
        to confirm.
      </Typography>
      <TextField
        fullWidth
        size="small"
        value={value}
        autoComplete="off"
        placeholder={phrase}
        onChange={(event) => onChange(event.target.value)}
        slotProps={{ htmlInput: { 'aria-labelledby': id } }}
      />
    </Box>
  );
};
