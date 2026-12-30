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

import { Alert } from '@mui/material';
import { AlertButton } from './AlertButton';
import { OmError } from './OmError';
import { useResumeBackupSchedules } from '../backupPolicyHooks';
import { SCHEDULE_STATE_TEXT } from '../backupSchedule';
import { exactTime } from '../format';
import { writeErrorText } from '../settingsHooks';

/** That a restore put a cluster's scheduled backups on hold, with the way for an admin to end it; nothing without a hold. */
export const BackupScheduleHold = ({
  clusterId,
  since,
  canMutate,
}: {
  clusterId: string;
  since: string | null | undefined;
  canMutate: boolean;
}) => {
  const resume = useResumeBackupSchedules();
  return (
    <>
      {since && (
        <Alert
          severity="warning"
          data-testid="om-schedule-hold"
          action={
            canMutate ? (
              <AlertButton
                severity="warning"
                disabled={resume.isPending}
                onClick={() => resume.mutate(clusterId)}
              >
                Resume scheduled backups
              </AlertButton>
            ) : undefined
          }
        >
          {SCHEDULE_STATE_TEXT.BACKUP_SCHEDULE_STATE_HELD} The restore began{' '}
          {exactTime(since)}.
        </Alert>
      )}
      {resume.isError && (
        <OmError
          placement="item"
          title="Could not resume the scheduled backups"
          messages={writeErrorText(resume.error)}
        />
      )}
    </>
  );
};
