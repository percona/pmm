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
import {
  Alert,
  Box,
  Button,
  Checkbox,
  FormControlLabel,
  Stack,
  Typography,
} from '@mui/material';
import { ConfirmPhraseField } from './ConfirmPhraseField';
import {
  RESTART_AGENTS,
  blockStaysText,
  writesRisk,
  type PartlyRestored,
} from '../restores';
import type { OmRestore } from '../types';

/** What an abandon of a restore is sent with. */
export interface AbandonChoice {
  confirmPhrase?: string;
  allowWrites?: boolean;
}

/** Gives a failed restore up, with a say in whether applications may write again. */
export const AbandonRestore = ({
  restore,
  partlyRestored,
  busy,
  error,
  onBack,
  onAbandon,
}: {
  restore: OmRestore;
  /** How the cluster stays marked. */
  partlyRestored: PartlyRestored;
  busy: boolean;
  error: ReactNode;
  onBack: () => void;
  onAbandon: (choice: AbandonChoice) => void;
}) => {
  const [phrase, setPhrase] = useState('');
  // Until it is touched, the box follows what the server would do.
  const [chosen, setChosen] = useState<boolean | null>(null);
  const blocked = restore.write_block !== 'WRITE_BLOCK_STATE_OFF';
  const allowWrites = chosen ?? restore.abandon_allows_writes;
  const stays = blockStaysText(restore.write_block_stays_reason);
  const risk = writesRisk(restore, partlyRestored);
  const wanted = restore.confirm_phrase;
  return (
    <Stack sx={{ gap: 2 }} data-testid="om-restore-abandon">
      <Alert severity="warning">
        PMM stops working on this restore. It does not repair or undo anything.
        {partlyRestored === true &&
          ' The cluster stays marked as partly restored, and backups stay refused.'}
        {partlyRestored !== true &&
          (partlyRestored || restore.may_be_writing) &&
          ' The cluster may be only partly restored, so PMM marks it and refuses backups until a restore succeeds or somebody marks it as repaired.'}
      </Alert>
      {restore.may_be_writing && (
        <Alert severity="warning" data-testid="om-restore-restart-agents">
          The restore may go on without PMM. {RESTART_AGENTS}
        </Alert>
      )}
      {blocked && (
        <Box>
          <FormControlLabel
            control={
              <Checkbox
                checked={allowWrites}
                onChange={(event) => setChosen(event.target.checked)}
              />
            }
            label="Allow applications to write again"
          />
          {allowWrites && risk && (
            <Alert severity="warning" data-testid="om-restore-writes-risk">
              {risk}
            </Alert>
          )}
          {!allowWrites && (
            <Typography variant="body2">
              PMM's write block stays on until somebody allows writes.
              {stays && ` ${stays}`}
            </Typography>
          )}
        </Box>
      )}
      {wanted && (
        <ConfirmPhraseField
          phrase={wanted}
          value={phrase}
          onChange={setPhrase}
        />
      )}
      {error}
      <Stack direction="row" sx={{ gap: 1, justifyContent: 'flex-end' }}>
        <Button disabled={busy} onClick={onBack}>
          Back
        </Button>
        <Button
          variant="contained"
          color="error"
          disabled={busy || (!!wanted && phrase !== wanted)}
          onClick={() =>
            onAbandon({
              ...(wanted ? { confirmPhrase: phrase } : {}),
              ...(blocked ? { allowWrites } : {}),
            })
          }
        >
          Abandon restore
        </Button>
      </Stack>
    </Stack>
  );
};
