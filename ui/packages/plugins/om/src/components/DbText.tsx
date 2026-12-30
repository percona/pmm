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

import { useState, type ReactNode } from 'react';
import { Box, Button, Stack } from '@mui/material';
import { dbTextParts } from '../dbText';

/** Text that holds names from a database, always as plain text, with each character that would not show as an outlined code. */
export const DbText = ({
  value,
  name = false,
}: {
  value: string;
  /** Whether the whole text is one name, shown in monospace. */
  name?: boolean;
}) => {
  const parts = dbTextParts(value);
  if (!name && !parts.some(({ hidden }) => hidden)) {
    return value;
  }
  return (
    <Box
      component="bdi"
      sx={{
        overflowWrap: 'anywhere',
        whiteSpace: name ? 'pre-wrap' : undefined,
        fontFamily: name ? 'monospace' : undefined,
      }}
    >
      {parts.map(({ text, hidden }, index) =>
        hidden ? (
          <Box
            key={index}
            component="span"
            data-testid="om-hidden-character"
            sx={{
              border: 1,
              borderRadius: 0.5,
              fontFamily: 'monospace',
              fontSize: '0.75em',
              mx: 0.25,
              px: 0.25,
            }}
          >
            {text}
          </Box>
        ) : (
          text
        )
      )}
    </Box>
  );
};

const SHORT_LIST = 20;

/** Names from a database, the first of them until all are asked for. */
export const DbNameList = ({
  names,
  total = names.length,
  detail,
}: {
  names: string[];
  /** How many there are, when the server sent the first only. */
  total?: number;
  /** What follows the name at an index. */
  detail?: (index: number) => ReactNode;
}) => {
  const [all, setAll] = useState(false);
  const shown = all ? names : names.slice(0, SHORT_LIST);
  return (
    <Stack sx={{ alignItems: 'flex-start' }}>
      <Box component="ul" sx={{ m: 0, pl: 2.5 }}>
        {shown.map((name, index) => (
          <li key={index}>
            <DbText value={name} name />
            {detail?.(index)}
          </li>
        ))}
      </Box>
      {shown.length < names.length && (
        <Button size="small" color="inherit" onClick={() => setAll(true)}>
          Show all {names.length}
        </Button>
      )}
      {total > names.length && (
        <span>and {total - names.length} more not listed</span>
      )}
    </Stack>
  );
};
