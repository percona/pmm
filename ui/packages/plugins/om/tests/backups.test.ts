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

import { describe, expect, it } from 'vitest';
import {
  backupFailure,
  backupRefusal,
  backupWarnings,
  deleteRefusal,
  isBackupIncomplete,
  isBackupStalled,
  openPbmOperation,
  openWorkText,
  restoreRefusal,
  storageText,
  takenByText,
  wayOutOf,
} from '../src/backups';
import type { OmOperationStep, OmPbmSummary, OmSetting } from '../src/types';
import {
  BACKUP_ON,
  CLUSTER,
  aBackup,
  aStep,
  aSummary,
  anOperation,
  setting,
} from './backupServer';
import { aRestore } from './restoreFixtures';

const gate = (
  summary: Partial<OmPbmSummary> = {},
  settings: OmSetting[] | undefined = BACKUP_ON,
  operations = [] as ReturnType<typeof anOperation>[]
) => ({
  summary: aSummary(summary),
  settings,
  operations,
  clusterId: CLUSTER,
});

const failed = (reason: string, kind = 'backup.run') =>
  anOperation({ kind, status: 'failed', failure_reason: reason });

describe('backupRefusal', () => {
  it('refuses nothing on a ready cluster', () => {
    expect(backupRefusal(gate())).toBe('');
  });

  it("does not count an arbiter's agent, which never reaches the storage", () => {
    const agents = [
      { role: 'P', ok: true, storage_error: false },
      { role: 'A', ok: false, storage_error: true },
    ] as OmPbmSummary['agents'];
    expect(backupRefusal(gate({ agents }))).toBe('');
  });

  it.each([
    [
      'backup is off for this PMM',
      gate({}, [
        setting('backup.allowed', false),
        setting('backup.enabled', true),
      ]),
      /switched off/,
    ],
    [
      'the cluster has backup off',
      gate({}, [setting('backup.allowed', true)]),
      /not enabled/,
    ],
    ["PBM is not PMM's", gate({ backup_owner: '' }), /has not installed PBM/],
    [
      'no storage is set',
      gate({ configure: { state: 'none', operation_id: '' } }),
      /no backup storage/,
    ],
    [
      'the settings are not applied',
      gate({ configure: { state: 'pending_apply', operation_id: '' } }),
      /not applied to PBM yet/,
    ],
    [
      'PMM does not know which settings PBM has',
      gate({
        configure: {
          state: 'pending_apply',
          operation_id: '',
          reason: 'config_unknown',
        },
      }),
      /does not know which backup settings PBM on this cluster has/,
    ],
    [
      'a change of the storage key did not finish',
      gate({
        configure: {
          state: 'pending_apply',
          operation_id: '',
          reason: 'storage_change_unfinished',
        },
      }),
      /did not finish on every member\. Apply .* first, for which every member has to be connected/,
    ],
    [
      'the settings give no configuration',
      gate({
        configure: {
          state: 'cannot_apply',
          operation_id: '',
          detail: 'the bucket is missing',
        },
      }),
      /cannot apply this cluster's backup settings to PBM: the bucket is missing/,
    ],
    [
      'an agent cannot reach the storage',
      gate({
        agents: [
          { role: 'S', ok: false, storage_error: true },
        ] as unknown as OmPbmSummary['agents'],
      }),
      /cannot reach the storage/,
    ],
    [
      'PBM is busy',
      gate({ running: { type: 'restore', status: 'running' } }),
      /running a restore/,
    ],
    [
      'another backup operation is open',
      gate({}, BACKUP_ON, [anOperation({ kind: 'pbm.uninstall' })]),
      /removing PBM/,
    ],
    [
      'the last backup failed',
      gate({}, BACKUP_ON, [failed('backup_stalled')]),
      /Resume or abandon it/,
    ],
  ])('refuses when %s', (_when, input, text) => {
    expect(backupRefusal(input)).toMatch(text);
  });

  it('leaves the judgement to the server where a read is missing or stale', () => {
    expect(
      backupRefusal({
        summary: undefined,
        settings: undefined,
        operations: undefined,
        clusterId: CLUSTER,
      })
    ).toBe('');
    expect(
      backupRefusal(
        gate({ stale: true, running: { type: 'backup', status: 'running' } })
      )
    ).toBe('');
  });
});

describe('backupRefusal of an operation without a sign of life', () => {
  const again = /Configure PBM, even if they are unchanged/;

  it.each([
    ['resync', /^PBM was reading the storage anew and gave no sign of life/],
    ['delete', /^A delete that PMM cannot match to one of its own gave/],
    ['deletePitr', /^A delete that PMM cannot match to one of its own gave/],
    ['cleanup', /^A delete that PMM cannot match to one of its own gave/],
    [
      'restore',
      /^PBM names a restore that gave no sign of life\. Check the cluster and pbm-agent on its members\. Once nothing runs any more, apply/,
    ],
    ['replay', /^PBM names a replay that gave no sign of life\. Check the/],
  ])('names what a %s left and the way out', (type, text) => {
    const refusal = backupRefusal(
      gate({ running: { type, status: '', stalled: true } })
    );
    expect(refusal).toMatch(text);
    expect(refusal).toMatch(again);
  });

  it.each([
    'pbm_resync_stalled',
    'pbm_delete_stalled',
    'pbm_restore_stalled',
    'pbm_operation_stalled',
  ])('lets an operation that failed with %s be abandoned only', (reason) => {
    expect(wayOutOf(failed(reason, 'backup.run'))).toBe('abandon');
    expect(wayOutOf(failed(reason, 'backup.delete'))).toBe('abandon');
  });
});

describe('backupRefusal of a partly restored cluster', () => {
  it('comes before the open work', () => {
    const summary = { partly_restored_since: '2026-12-24T10:00:00Z' };
    expect(
      backupRefusal(gate(summary, BACKUP_ON, [failed('x', 'restore.run')]))
    ).toBe(
      'The cluster is only partly restored. Restore a backup, or mark it as repaired.'
    );
    expect(
      backupRefusal(
        gate({ ...summary, partly_restored_uncertain: true }, BACKUP_ON, [])
      )
    ).toBe(
      'The cluster may be only partly restored. Restore a backup, or mark it as repaired.'
    );
  });
});

describe('restoreRefusal', () => {
  const refusal = (
    backup: Parameters<typeof aBackup>[0] = {},
    input = gate(),
    failedRestore?: ReturnType<typeof aRestore>
  ) => restoreRefusal(aBackup(backup), { ...input, failedRestore });
  const busy = (kind: string, status: 'running' | 'failed' = 'running') =>
    gate({}, BACKUP_ON, [anOperation({ kind, status })]);

  it.each([
    ["PBM is not PMM's", {}, gate({ backup_owner: '' }), /not installed PBM/],
    [
      'it is missing',
      { status: 'BACKUP_STATUS_MISSING' },
      gate(),
      /does not list this backup/,
    ],
    [
      'it did not finish',
      { status: 'BACKUP_STATUS_FAILED' },
      gate(),
      'Only a finished backup can be restored.',
    ],
    ['it is physical', { type: 'physical' }, gate(), /full logical backups/],
    ['it is selective', { warnings: ['selective'] }, gate(), /full logical/],
    [
      'a delete of it was sent',
      { warnings: ['delete_sent'] },
      gate(),
      /delete of this backup did not finish/,
    ],
    ['a backup runs', {}, busy('backup.run'), /is backing up this cluster/],
    ['a restore runs', {}, busy('restore.run'), /is restoring this cluster/],
    ['a delete failed', {}, busy('backup.delete', 'failed'), /did not finish/],
    [
      'no storage is applied',
      {},
      gate({ configure: { state: 'none', operation_id: '' } }),
      /no backup storage/,
    ],
    [
      'the settings are not applied, also after a failed restore',
      {},
      gate(
        { configure: { state: 'pending_apply', operation_id: '' } },
        BACKUP_ON,
        [anOperation({ kind: 'restore.run', status: 'failed' })]
      ),
      /not applied to PBM yet/,
    ],
    [
      'the settings give no configuration',
      {},
      gate({
        configure: { state: 'cannot_apply', operation_id: '', detail: 'why' },
      }),
      /cannot apply this cluster's backup settings to PBM: why/,
    ],
  ] as const)('refuses when %s', (_when, backup, input, text) => {
    expect(
      refusal({ ...backup } as Parameters<typeof aBackup>[0], input)
    ).toMatch(text);
  });

  it('refuses while a failed restore may still write, and only then', () => {
    const failedRestore = busy('restore.run', 'failed');
    expect(refusal({}, failedRestore, aRestore({ may_be_writing: true }))).toBe(
      'An earlier restore may still be running. Resume or abandon it first.'
    );
    expect(refusal({}, failedRestore, aRestore())).toBe('');
    expect(refusal({}, failedRestore)).toBe('');
  });

  it('does not mind backup switched off, a partly restored cluster or an open check', () => {
    expect(refusal({}, gate({}, [setting('backup.allowed', false)]))).toBe('');
    expect(
      refusal({}, gate({ partly_restored_since: '2026-12-24T10:00:00Z' }))
    ).toBe('');
    expect(refusal({}, busy('restore.check'))).toBe('');
  });
});

describe('deleteRefusal', () => {
  it('allows a finished backup, also with backup off for the cluster', () => {
    expect(
      deleteRefusal(aBackup(), gate({}, [setting('backup.allowed', true)]))
    ).toBe('');
  });

  it.each([
    ['a running one', { status: 'BACKUP_STATUS_RUNNING' }, /still running/],
    ['a missing one', { status: 'BACKUP_STATUS_MISSING' }, /does not list/],
    ['an incremental one', { type: 'incremental' }, /incremental/],
  ] as const)('refuses %s', (_what, overrides, text) => {
    expect(deleteRefusal(aBackup(overrides), gate())).toMatch(text);
  });

  it.each([
    ["PBM is not PMM's", gate({ backup_owner: '' }), /has not installed PBM/],
    [
      'backup is off for this PMM',
      gate({}, [setting('backup.allowed', false)]),
      /switched off/,
    ],
    [
      'another backup operation is open',
      gate({}, BACKUP_ON, [anOperation()]),
      /backing up this cluster/,
    ],
    [
      'no storage is applied',
      gate({ configure: { state: 'none', operation_id: '' } }),
      /no backup storage/,
    ],
  ])('refuses any backup when %s', (_when, input, text) => {
    expect(deleteRefusal(aBackup(), input)).toMatch(text);
  });
});

describe('wayOutOf', () => {
  it.each([
    ['pbm.install', 'pbm_version_too_old', 'abandon'],
    ['pbm.install', 'pbm_agent_present', 'resume'],
    ['pbm.uninstall', 'pbm_version_too_old', 'resume'],
    ['backup.run', 'backup_failed', 'dismiss'],
    ['backup.run', 'backup_cancelled', 'dismiss'],
    ['backup.run', 'start_ambiguous', 'abandon'],
    ['backup.run', 'namespaces_missing', 'abandon'],
    ['backup.run', 'backup_missing', 'resume'],
    ['backup.run', 'backup_stalled', 'resume'],
    ['backup.run', 'constructor', 'resume'],
    ['backup.delete', 'backup_record_changed', 'abandon'],
    ['backup.delete', 'backup_type_changed', 'abandon'],
    ['backup.delete', 'newer_backup_gone', 'abandon'],
    ['backup.delete', 'backup_kept', 'abandon'],
    ['backup.delete', 'delete_not_done', 'resume'],
  ])('of a failed %s with %s is %s', (kind, reason, wayOut) => {
    expect(wayOutOf(failed(reason, kind))).toBe(wayOut);
  });
});

describe('backupFailure', () => {
  const started = [
    aStep('backup_preflight', 'succeeded'),
    aStep('backup_start', 'succeeded'),
  ];
  const watching = [...started, aStep('backup_observe', 'failed')];

  it.each([
    ['backup_stalled', watching],
    ['backup_missing', watching],
    ['operation_timed_out', watching],
    // A resume that never ran its new attempt.
    [
      'operation_timed_out',
      [...watching, aStep('backup_observe', 'planned', 2)],
    ],
    ['start_ambiguous', [aStep('backup_start', 'failed')]],
    ['operation_timed_out', [aStep('backup_start', 'running')]],
  ] as [string, OmOperationStep[]][])(
    'never says the backup failed while PBM may run it (%s)',
    (reason, steps) => {
      const { severity, text, abandonWarning } = backupFailure(
        failed(reason),
        steps
      );
      expect(severity).toBe('warning');
      expect(text).toMatch(/^PMM (stopped watching|could not confirm)/);
      expect(abandonWarning).toMatch(/PBM may still be running this backup/);
    }
  );

  it.each([
    ['backup_failed', watching, 'The backup did not finish.'],
    ['backup_cancelled', watching, 'The backup did not finish.'],
    [
      'pbm_busy',
      [aStep('backup_start', 'failed')],
      'The backup did not start.',
    ],
    [
      'operation_timed_out',
      [aStep('backup_start', 'failed'), aStep('backup_start', 'planned', 2)],
      'The backup did not start.',
    ],
    [
      'namespaces_missing',
      [
        ...started,
        aStep('backup_observe', 'succeeded'),
        aStep('backup_manifest', 'failed'),
      ],
      'The backup finished, but it lacks namespaces the cluster had.',
    ],
    [
      'agent_stale',
      [aStep('backup_preflight', 'failed')],
      'The backup did not start.',
    ],
    [
      'manifest_unreadable',
      [
        ...started,
        aStep('backup_observe', 'succeeded'),
        aStep('backup_manifest', 'failed'),
      ],
      'The backup finished, but PMM could not check what it holds.',
    ],
  ] as [string, OmOperationStep[], string][])(
    'says what is known of one that ended (%s)',
    (reason, steps, text) => {
      expect(backupFailure(failed(reason), steps)).toMatchObject({
        text,
        abandonWarning: '',
      });
    }
  );

  it('calls missing namespaces an error, as PMM did check', () => {
    expect(
      backupFailure(failed('namespaces_missing'), [
        aStep('backup_observe', 'succeeded'),
      ]).severity
    ).toBe('error');
  });
});

describe('backupFailure of a delete', () => {
  it.each([
    ['sent', true, [aStep('backup_delete', 'succeeded')]],
    ['of an unknown outcome', true, [aStep('backup_delete', 'unknown')]],
    [
      'sent before a resume that has not sent it again',
      true,
      [
        aStep('backup_delete', 'succeeded'),
        aStep('backup_delete', 'planned', 2),
      ],
    ],
    ['failed, with nothing deleted', false, [aStep('backup_delete', 'failed')]],
    ['never sent', false, [aStep('backup_delete_check', 'failed')]],
  ] as [string, boolean, OmOperationStep[]][])(
    'tells whether PBM may still delete for one %s',
    (_what, warns, steps) => {
      const { abandonWarning } = backupFailure(
        failed('operation_timed_out', 'backup.delete'),
        steps
      );
      expect(abandonWarning).toBe(
        warns
          ? 'PBM may still be deleting this backup; PMM stops following it.'
          : ''
      );
    }
  );
});

describe('backupWarnings', () => {
  it.each([
    [
      'stalled',
      'PBM reports that this backup stopped making progress; PBM may still be running it',
    ],
    [
      'namespaces_missing',
      'This backup lacks collections that existed when it ended; a restore will not bring them back',
    ],
    ['selective', 'This backup holds some namespaces only'],
    ['incompatible', /cannot restore this backup/],
    ['start_adopted', /did not confirm this backup's start/],
    [
      'ddl_during_backup',
      'Collections or indexes were changed while this backup ran; it may not restore',
    ],
    [
      'ddl_unknown',
      'PMM could not check whether collections or indexes were changed while this backup ran',
    ],
    ['namespaces_truncated', /namespace list is incomplete/],
    ['delete_sent', /does not know whether all of its files/],
    [
      'pbm_error',
      /shows this backup with an error, for example because files of it are missing/,
    ],
    ['new_code', /new_code/],
  ])('puts %s in words', (code, text) => {
    expect(backupWarnings(aBackup({ warnings: [code] }))).toEqual([
      expect.objectContaining({ code, text: expect.stringMatching(text) }),
    ]);
  });

  it.each(['stalled', 'namespaces_missing', 'delete_sent', 'pbm_error'])(
    'shows %s as a warning, not as information',
    (code) => {
      expect(backupWarnings(aBackup({ warnings: [code] }))[0].severity).toBe(
        'warning'
      );
    }
  );
});

describe('isBackupStalled', () => {
  it('holds for a failed backup that carries the code', () => {
    const stalled = aBackup({
      status: 'BACKUP_STATUS_FAILED',
      warnings: ['stalled'],
    });
    expect(isBackupStalled(stalled)).toBe(true);
    expect(isBackupStalled({ ...stalled, warnings: [] })).toBe(false);
    expect(isBackupStalled({ ...stalled, warnings: null })).toBe(false);
    expect(isBackupStalled({ ...stalled, status: 'BACKUP_STATUS_DONE' })).toBe(
      false
    );
  });
});

describe('isBackupIncomplete', () => {
  it('holds for a finished backup that carries the code', () => {
    const incomplete = aBackup({ warnings: ['namespaces_missing'] });
    expect(isBackupIncomplete(incomplete)).toBe(true);
    expect(isBackupIncomplete({ ...incomplete, warnings: [] })).toBe(false);
    expect(
      isBackupIncomplete({ ...incomplete, status: 'BACKUP_STATUS_MISSING' })
    ).toBe(false);
  });
});

describe('openPbmOperation', () => {
  const restore = (id: string, status: 'failed' | 'running') =>
    anOperation({ id, kind: 'restore.run', status });

  it('prefers the one at work over the failed restore it may repair', () => {
    const operations = [
      restore('op-failed', 'failed'),
      anOperation({ id: 'op-check', kind: 'restore.check' }),
    ];
    expect(openPbmOperation(operations, CLUSTER)?.id).toBe('op-check');
  });

  it('takes the newest of several, and none that ended', () => {
    const operations = [
      anOperation({ id: 'op-done', kind: 'restore.run', status: 'abandoned' }),
      restore('op-new', 'failed'),
      restore('op-old', 'failed'),
    ];
    expect(openPbmOperation(operations, CLUSTER)?.id).toBe('op-new');
    expect(openPbmOperation(operations, 'cluster-2')).toBeUndefined();
  });
});

describe('openWorkText of a restore', () => {
  it.each([
    ['restore.check', 'checking', /checking a backup .* before a restore/],
    ['restore.run', 'checking', /is preparing a restore/],
    ['restore.run', 'running', /is restoring this cluster/],
    ['restore.run', 'awaiting_confirmation', /restore .* awaits confirmation/],
    ['restore.run', 'failed', /last restore did not finish/],
    ['cluster.allow_writes', 'running', /allowing writes again/],
    [
      'cluster.allow_writes',
      'awaiting_confirmation',
      /Allowing writes again awaits confirmation/,
    ],
  ] as const)('names a %s that is %s', (kind, status, text) => {
    expect(openWorkText(anOperation({ kind, status })).text).toMatch(text);
  });
});

describe('openWorkText', () => {
  it('never says that a stalled backup failed, and leads to its way out', () => {
    const { severity, text, hint } = openWorkText(failed('backup_stalled'));
    expect(severity).toBe('warning');
    expect(text).not.toMatch(/fail/);
    expect(hint).toMatch(/^Resume or abandon it/);
    expect(openWorkText(failed('backup_failed')).hint).toMatch(/^Dismiss it/);
  });
});

describe('openWorkText of an operation that cannot be resumed', () => {
  it.each(['start_ambiguous', 'namespaces_missing'])(
    'tells to abandon it only (%s)',
    (reason) => {
      expect(openWorkText(failed(reason)).hint).toBe(
        'Abandon it before you start another backup operation.'
      );
    }
  );
});

describe('storageText', () => {
  it.each([
    [{ type: 's3', s3: { bucket: 'prod' } }, 'S3 bucket prod'],
    [
      {
        type: 's3_compatible',
        s3: { bucket: 'prod', endpoint: 'https://minio' },
      },
      'S3-compatible bucket prod at https://minio',
    ],
    [
      { type: 'filesystem', filesystem: { path: '/backups' } },
      'Directory /backups',
    ],
    [undefined, ''],
  ])('names %j', (value, text) => {
    expect(storageText([setting('backup.storage', value)])).toBe(text);
  });
});

describe('the rule that keeps a backup', () => {
  it.each([
    [{}, 'PMM'],
    [{ rule_id: 'r', rule_name: 'daily' }, 'PMM (rule daily)'],
    [
      {
        origin: 'BACKUP_ORIGIN_SCHEDULED' as const,
        rule_id: 'r',
        rule_name: 'daily',
      },
      'PMM, on schedule (rule daily)',
    ],
    [{ rule_id: 'r', rule_name: '' }, 'PMM (rule removed)'],
    [{ origin: 'BACKUP_ORIGIN_FOUND' as const }, 'Found in storage'],
  ])('names who took %o', (overrides, text) => {
    expect(takenByText(aBackup(overrides))).toBe(text);
  });

  it('leaves one that PMM cannot judge to a person', () => {
    expect(backupWarnings(aBackup({ cleanup_unjudged: true }))).toEqual([
      {
        code: 'cleanup_unjudged',
        severity: 'info',
        text: 'PMM cannot tell whether this backup is good, so it does not delete it for its rule. If you do not need it, delete it yourself',
      },
    ]);
  });

  it('warns about one that waits to be deleted, or could not be', () => {
    expect(backupWarnings(aBackup())).toEqual([]);
    expect(
      backupWarnings(
        aBackup({
          cleanup_unconfirmed: true,
          cleanup_tries: 3,
          cleanup_error: 'storage unreachable',
        })
      )
    ).toEqual([
      {
        code: 'cleanup_unconfirmed',
        severity: 'info',
        text: 'Its rule does not keep this backup, or will not after the next good one. PMM deletes it only after an admin allows that in the backup schedule',
      },
      {
        code: 'cleanup_failed',
        severity: 'warning',
        text: 'Its rule does not keep this backup any more, but PMM could not delete it: storage unreachable',
      },
    ]);
  });
});
