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
import { bootstrapStepLabel } from '../src/constants';
import { formatRunElapsed } from '../src/format';
import {
  runFailureLines,
  runFailures,
  runHasFailure,
  runReasons,
  runSummaryLine,
  stepFailureReason,
} from '../src/runSummary';
import type {
  OmBootstrapHost,
  OmBootstrapStep,
  OmGetBootstrapRunResponse,
} from '../src/types';

const STARTED = '2026-01-01T00:00:00Z';
const NOW = Date.parse(STARTED) + 192_000;
const name = (id: string) => `node-${id}`;

function step(
  stepName: string,
  status: OmBootstrapStep['status'],
  attemptCount = 1
): OmBootstrapStep {
  return { name: stepName, status, attempt_count: attemptCount };
}

function host(
  id: string,
  steps: OmBootstrapStep[],
  overrides: Partial<OmBootstrapHost> = {}
): OmBootstrapHost {
  return {
    host: id,
    steps,
    rollback_steps: [
      step('stop_service', 'pending'),
      step('remove_data', 'pending'),
    ],
    finalize_steps: [step('a_finalize_step', 'pending')],
    ...overrides,
  };
}

function run(
  overrides: Partial<OmGetBootstrapRunResponse> = {}
): OmGetBootstrapRunResponse {
  return {
    run_id: 'run-abc',
    status: 'running',
    hosts: [],
    run_steps: [step('initiate_replica_set', 'pending')],
    replica_set_name: 'rs0',
    mongodb_version: '7.0.8',
    started_at: STARTED,
    cancel_requested: false,
    ...overrides,
  };
}

const installing = (status: OmBootstrapStep['status']) => [
  step('pre_check', 'succeeded'),
  step('install_package', status),
];

describe('bootstrapStepLabel', () => {
  it('labels a step PMM Extensions is known to send', () => {
    expect(bootstrapStepLabel('install_package')).toBe('Installing packages');
  });

  it('labels the steps an install planned before initiate_replica_set', () => {
    expect(bootstrapStepLabel('rs_initiate')).toBe(
      'Initiating the replica set'
    );
    expect(bootstrapStepLabel('create_admin_user')).toBe(
      'Creating the administrator user'
    );
    expect(bootstrapStepLabel('create_pmm_monitoring_user')).toBe(
      'Creating the PMM monitoring user'
    );
    expect(bootstrapStepLabel('enable_auth')).toBe('Enabling authentication');
  });

  it('falls back to the raw key for a step it does not know', () => {
    expect(bootstrapStepLabel('tune_kernel')).toBe('tune_kernel');
  });

  it('does not mistake an Object prototype key for a label', () => {
    expect(bootstrapStepLabel('constructor')).toBe('constructor');
  });
});

describe('formatRunElapsed', () => {
  it('counts up to now while a run has no finish time', () => {
    expect(formatRunElapsed(STARTED, null, NOW)).toBe('3m 12s');
  });

  it('stops at the finish time once there is one', () => {
    expect(formatRunElapsed(STARTED, '2026-01-01T00:01:00Z', NOW)).toBe('1m');
  });

  it('reads a clock behind the server as just started', () => {
    expect(formatRunElapsed(STARTED, null, Date.parse(STARTED) - 5000)).toBe(
      '0s'
    );
  });
});

describe('runSummaryLine', () => {
  it('counts every forward step and names the current one, on the nodes running it', () => {
    const line = runSummaryLine(
      run({
        hosts: [
          host('a', installing('running')),
          host('b', installing('running')),
          host('c', installing('succeeded')),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Step 2 of 4: Installing packages on 2 nodes, running for 3m 12s'
    );
  });

  it('leaves the elapsed time off, as a prefix of the full line, when now is null', () => {
    const subject = run({
      hosts: [
        host('a', installing('running')),
        host('b', installing('running')),
      ],
    });

    const line = runSummaryLine(subject, name, null);

    expect(line).toBe('Step 2 of 4: Installing packages on 2 nodes');
    expect(runSummaryLine(subject, name, NOW)).toBe(
      `${line}, running for 3m 12s`
    );
  });

  it('counts the nodes left when none is running the step yet', () => {
    const line = runSummaryLine(
      run({
        hosts: [
          host('a', installing('pending')),
          host('b', installing('succeeded')),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Step 2 of 4: Installing packages on 1 node, running for 3m 12s'
    );
  });

  it('says nothing about nodes for a run-level step', () => {
    const line = runSummaryLine(
      run({
        hosts: [host('a', installing('succeeded'))],
        run_steps: [step('initiate_replica_set', 'running')],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Step 3 of 4: Forming the replica set and creating users, running for 3m 12s'
    );
  });

  it('says the run is starting while nothing has been dispatched', () => {
    const line = runSummaryLine(
      run({ hosts: [host('a', [step('pre_check', 'pending')])] }),
      name,
      NOW
    );

    expect(line).toBe('Starting, running for 3m 12s');
  });

  it('says which step failed and where, by node name', () => {
    const line = runSummaryLine(
      run({
        status: 'failed',
        finished_at: '2026-01-01T00:02:00Z',
        hosts: [
          host('a', installing('succeeded')),
          host('b', installing('failed')),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Failed at step 2 of 4: Installing packages on node-b, after 2m'
    );
  });

  it('follows the rollback while it is in flight', () => {
    const line = runSummaryLine(
      run({
        hosts: [
          host('a', installing('failed'), {
            rollback_steps: [
              step('stop_service', 'succeeded'),
              step('remove_data', 'running'),
            ],
          }),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Rolling back, step 2 of 2: Removing data directories on 1 node, running for 3m 12s'
    );
  });

  it('reports a failed teardown step rather than a rollback still going', () => {
    const line = runSummaryLine(
      run({
        cancel_requested: true,
        hosts: [
          host('a', installing('pending'), {
            rollback_steps: [
              step('stop_service', 'succeeded'),
              step('remove_data', 'failed', 2),
            ],
          }),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Rollback failed at step 2 of 2: Removing data directories on node-a, running for 3m 12s'
    );
  });

  it('reports a failed teardown step over the forward failure that started it', () => {
    const line = runSummaryLine(
      run({
        status: 'failed',
        finished_at: '2026-01-01T00:02:00Z',
        hosts: [
          host('a', installing('failed'), {
            rollback_steps: [
              step('stop_service', 'failed'),
              step('remove_data', 'pending'),
            ],
          }),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Rollback failed at step 1 of 2: Stopping mongod on node-a, after 2m'
    );
  });

  // pmm-managed dispatches a failed step once more before giving up on it.
  it('says a failed step is being retried while it has an attempt left', () => {
    const line = runSummaryLine(
      run({
        hosts: [
          host('a', installing('running')),
          host('b', installing('failed')),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Step 2 of 4: Installing packages failed on node-b, retrying, running for 3m 12s'
    );
  });

  it('says a step failed once its retry failed too', () => {
    const line = runSummaryLine(
      run({
        hosts: [
          host('a', [
            step('pre_check', 'succeeded'),
            step('install_package', 'failed', 2),
          ]),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Failed at step 2 of 4: Installing packages on node-a, after 3m 12s'
    );
  });

  it('says a failed teardown step is being retried while it has an attempt left', () => {
    const line = runSummaryLine(
      run({
        cancel_requested: true,
        hosts: [
          host('a', installing('pending'), {
            rollback_steps: [
              step('stop_service', 'succeeded'),
              step('remove_data', 'failed'),
            ],
          }),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Rolling back, step 2 of 2: Removing data directories failed on node-a, retrying, running for 3m 12s'
    );
  });

  it('says where an aborted run stopped', () => {
    const line = runSummaryLine(
      run({
        status: 'rolled_back',
        finished_at: '2026-01-01T00:01:00Z',
        cancel_requested: true,
        hosts: [host('a', installing('pending'))],
      }),
      name,
      NOW
    );

    expect(line).toBe(
      'Stopped at step 2 of 4: Installing packages on 1 node, after 1m'
    );
  });

  // Counting past finished_at would jump back to it once confirm_monitoring lands,
  // since no later finish time reaches the UI.
  it('shows no time while monitoring is confirmed after PMM Extensions finished', () => {
    const line = runSummaryLine(
      run({
        status: 'succeeded',
        finished_at: '2026-01-01T00:01:00Z',
        run_steps: [step('initiate_replica_set', 'succeeded')],
        hosts: [
          host('a', installing('succeeded'), {
            finalize_steps: [
              step('a_finalize_step', 'succeeded'),
              step('confirm_monitoring', 'running'),
            ],
          }),
        ],
      }),
      name,
      NOW
    );

    expect(line).toBe('Step 5 of 5: Confirming PMM monitoring on 1 node');
  });

  it('has no line for a run that succeeded', () => {
    expect(
      runSummaryLine(
        run({
          status: 'succeeded',
          hosts: [host('a', installing('succeeded'))],
        }),
        name,
        NOW
      )
    ).toBeNull();
  });
});

describe('runHasFailure', () => {
  it('is true once a step is out of attempts, before the run status catches up', () => {
    expect(
      runHasFailure(
        run({
          hosts: [
            host('a', [
              step('pre_check', 'succeeded'),
              step('install_package', 'failed', 2),
            ]),
          ],
        })
      )
    ).toBe(true);
  });

  it('is false for a failed step about to be retried', () => {
    expect(
      runHasFailure(run({ hosts: [host('a', installing('failed'))] }))
    ).toBe(false);
  });

  // pre_check is not retried, and its failure starts the rollback instead.
  it('is true for a failed step once the run is rolling back', () => {
    expect(
      runHasFailure(
        run({
          hosts: [
            host('a', [step('pre_check', 'failed')], {
              rollback_steps: [step('stop_service', 'running')],
            }),
          ],
        })
      )
    ).toBe(true);
  });

  it('is true for a failed teardown step with no forward step failed', () => {
    expect(
      runHasFailure(
        run({
          cancel_requested: true,
          hosts: [
            host('a', installing('pending'), {
              rollback_steps: [step('stop_service', 'failed', 2)],
            }),
          ],
        })
      )
    ).toBe(true);
  });

  it('is false for a failed teardown step about to be retried', () => {
    expect(
      runHasFailure(
        run({
          cancel_requested: true,
          hosts: [
            host('a', installing('pending'), {
              rollback_steps: [step('stop_service', 'failed')],
            }),
          ],
        })
      )
    ).toBe(false);
  });

  it('is false for a run going normally', () => {
    expect(
      runHasFailure(run({ hosts: [host('a', installing('running'))] }))
    ).toBe(false);
  });
});

// An install with a bind address the node lacks: the reason, then the end of the
// output, in which the cause comes last.
const BIND_FAILURE =
  "Step 'run-script' failed: exit status 1 Starting mongod: Failed\n" +
  'uates to an empty string: NUMACTL\n' +
  'mongod.service: Control process exited, code=exited, status=48/n/a\n' +
  'Error setting up listener: setup bind :: caused by :: Cannot assign requested address\n' +
  ' (task history 4242)';

const failedWith = (
  stepName: string,
  detail: string,
  attemptCount = 2
): OmBootstrapStep => ({ ...step(stepName, 'failed', attemptCount), detail });

describe('stepFailureReason', () => {
  it('leads with the last line, and keeps the rest and the task history apart', () => {
    expect(stepFailureReason(BIND_FAILURE)).toEqual({
      excerpt:
        'Error setting up listener: setup bind :: caused by :: Cannot assign requested address',
      detail: BIND_FAILURE.replace(/\s*\(task history 4242\)$/, ''),
      taskHistoryId: '4242',
    });
  });

  it('takes a detail with no task history as it is', () => {
    expect(stepFailureReason('Ended FAILED with no output')).toEqual({
      excerpt: 'Ended FAILED with no output',
      detail: 'Ended FAILED with no output',
      taskHistoryId: null,
    });
  });

  it('cuts a long line from the front at a word, keeping its end', () => {
    const words = Array.from({ length: 60 }, (_, index) => `word${index}`);
    const { excerpt } = stepFailureReason(words.join(' '));

    expect(excerpt.startsWith('…word')).toBe(true);
    expect(excerpt.endsWith('word59')).toBe(true);
    expect(excerpt.length).toBeLessThanOrEqual(201);
  });

  it('cuts a long line with no word in it at the length alone', () => {
    const { excerpt } = stepFailureReason('x'.repeat(500));

    expect(excerpt).toBe(`…${'x'.repeat(200)}`);
  });
});

describe('runFailureLines', () => {
  const why = (failing: OmGetBootstrapRunResponse) =>
    runFailureLines(runFailures(failing, name));

  it('says why as soon as a step fails, before any retry or rollback', () => {
    const lines = why(
      run({
        hosts: [host('a', [failedWith('pre_check', 'port 27017 is taken', 1)])],
      })
    );

    expect(lines).toEqual([
      'Attempt 1 failed: port 27017 is taken (on node-a)',
    ]);
  });

  it('says why a step failed for good, during the rollback too', () => {
    const lines = why(
      run({
        hosts: [
          host(
            'a',
            [
              step('pre_check', 'succeeded'),
              failedWith('start_service', BIND_FAILURE),
            ],
            {
              rollback_steps: [step('stop_service', 'running')],
            }
          ),
        ],
      })
    );

    expect(lines).toEqual([
      'Why: Error setting up listener: setup bind :: caused by :: Cannot assign requested address (on node-a)',
    ]);
  });

  it('puts a failed rollback first, then why the rollback started', () => {
    const lines = why(
      run({
        status: 'failed',
        hosts: [
          host(
            'a',
            [failedWith('install_package', 'E: Unable to locate package')],
            {
              rollback_steps: [
                failedWith('remove_data', 'rm: Device or resource busy'),
              ],
            }
          ),
        ],
      })
    );

    expect(lines).toEqual([
      'Rollback failed: rm: Device or resource busy (on node-a)',
      'Why: E: Unable to locate package (on node-a)',
    ]);
  });

  it('says why a finalize step failed for good, which rolls the run back too', () => {
    const lines = why(
      run({
        hosts: [
          host('a', [step('pre_check', 'succeeded')], {
            finalize_steps: [
              failedWith('enable_auth', 'MongoServerError: not primary'),
            ],
            rollback_steps: [step('stop_service', 'running')],
          }),
        ],
      })
    );

    expect(lines).toEqual(['Why: MongoServerError: not primary (on node-a)']);
  });

  it('gives a detail that is only a task history no line, and keeps it for the details', () => {
    const failing = run({
      status: 'rolled_back',
      hosts: [
        host('a', [failedWith('install_package', ' (task history 4242)')]),
      ],
    });

    expect(why(failing)).toEqual([]);
    expect(runFailures(failing, name)[0].reason.taskHistoryId).toBe('4242');
  });

  it('gives a run that succeeded no reason, though monitoring was not confirmed', () => {
    const lines = why(
      run({
        status: 'succeeded',
        hosts: [
          host('a', [step('pre_check', 'succeeded')], {
            finalize_steps: [
              failedWith('confirm_monitoring', 'no service yet'),
            ],
          }),
        ],
      })
    );

    expect(lines).toEqual([]);
  });

  it('names every node a step failed on before its retry', () => {
    const lines = why(
      run({
        hosts: ['a', 'b'].map((id) =>
          host(id, [failedWith('install_package', 'E: timeout', 1)])
        ),
      })
    );

    expect(lines).toEqual(['Attempt 1 failed: E: timeout (on node-a, node-b)']);
  });

  it('names every node that failed the same way on one line', () => {
    const lines = why(
      run({
        status: 'rolled_back',
        hosts: ['a', 'b'].map((id) =>
          host(id, [
            failedWith('install_package', 'E: Unable to locate package'),
          ])
        ),
      })
    );

    expect(lines).toEqual([
      'Why: E: Unable to locate package (on node-a, node-b)',
    ]);
  });
});

describe('runReasons', () => {
  const reasons = (failing: OmGetBootstrapRunResponse) =>
    runReasons(failing, runFailures(failing, name));
  const ABORTED =
    'an operator requested cancellation; every host was rolled back';

  it('says an operator aborted the run before what a step said', () => {
    expect(
      reasons(
        run({
          status: 'rolled_back',
          cancel_requested: true,
          error: ABORTED,
          hosts: [host('a', [failedWith('install_package', 'E: timeout', 1)])],
        })
      )
    ).toEqual([ABORTED, 'Why: E: timeout (on node-a)']);
  });

  it("gives the run's error alone when no step says why", () => {
    expect(reasons(run({ status: 'rolled_back', error: ABORTED }))).toEqual([
      ABORTED,
    ]);
  });

  it("keeps the run's error first when only a failed rollback says why", () => {
    const error =
      'install_package failed on a after 2 attempts; rollback failed: remove_data';
    expect(
      reasons(
        run({
          status: 'failed',
          error,
          hosts: [
            host('a', [step('install_package', 'failed', 2)], {
              rollback_steps: [
                failedWith('remove_data', 'rm: Device or resource busy'),
              ],
            }),
          ],
        })
      )
    ).toEqual([
      error,
      'Rollback failed: rm: Device or resource busy (on node-a)',
    ]);
  });

  it('says nothing yet about a rollback step about to be retried', () => {
    expect(
      reasons(
        run({
          hosts: [
            host('a', [step('pre_check', 'succeeded')], {
              rollback_steps: [failedWith('purge_package', 'E: lock', 1)],
            }),
          ],
        })
      )
    ).toEqual([]);
  });
});
