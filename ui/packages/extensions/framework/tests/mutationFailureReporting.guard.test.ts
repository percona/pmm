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

import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

/**
 * Every mutation in PMM Extensions can be refused — the API restricts state-changing
 * routes to admins — so a call site that fires one and reports nothing leaves
 * the user with silence instead of a reason.
 *
 * A file that calls `.mutate` / `.mutateAsync` passes by using the shared
 * primitive (`ActionErrorAlert` / `useActionError` / `actionErrorMessage`) or
 * the form path (`mapSubmitError`), or by being listed in
 * {@link REPORTS_ITS_OWN_WAY} with the mechanism it uses instead.
 *
 * A new call site therefore has exactly two ways forward: adopt the primitive,
 * or state in the allowlist how the failure reaches the user. Adding nothing
 * fails this test.
 *
 * Scoped to `ui/packages` — the PMM Extensions derived framework and plugin packages,
 * which are compiled into hosts that need not mount a snackbar provider. PMM's
 * own app code under `ui/apps` keeps its toast conventions and is not scanned.
 *
 * Granularity is the file, not the individual call: a file that already reports
 * one action's failures passes even if a second mutation is added to it
 * unwired. Tightening that would mean parsing each call's surroundings, which
 * trades a mechanical check for a heuristic one; the omissions this guard
 * exists to catch were whole files with no failure path at all.
 */
const PACKAGES_DIR = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '..',
  '..',
  '..'
);

const PRIMITIVE_MARKERS = [
  'ActionErrorAlert',
  'useActionError',
  'actionErrorMessage',
  'mapSubmitError',
  // The JSX prop a caller owning a stop mutation passes to TaskHistoryTable, so
  // its failure renders above the rows the action was fired from. Matched with
  // the `={` so a same-named local `actionError` state cannot satisfy the guard
  // by accident.
  'actionError={',
];

/**
 * Call sites that already rendered a failure from PMM Extensions' own component tree
 * before the primitive existed, each with the mechanism it uses. They are
 * correct as they stand; migrating them onto the primitive can happen
 * opportunistically. Every entry must name where the message is rendered.
 */
const REPORTS_ITS_OWN_WAY: Record<string, string> = {
  'extensions/framework/src/components/ScheduledTasksPanel/ScheduledTasksPanel.tsx':
    'panel-level actionError / formError state rendered as an alert above the table',
  'extensions/framework/src/components/TaskHistoryTable/TaskFilesDialog.tsx':
    'in-dialog alert reading the download mutation error',
  'plugins/atw/src/hooks.ts':
    'exposes a combined `error` from the lifecycle mutations, rendered by IncidentListPage',
  'plugins/atw/src/CollectPane.tsx': 'form-level submitError banner',
  'plugins/atw/src/SendDialog.tsx':
    'in-dialog alert reading the mutation error',
  'plugins/atw/src/IncidentListPage.tsx':
    'inline alerts reading the create mutation and lifecycle errors',
  'plugins/atw/src/IncidentActions.tsx':
    'rename and delete dialogs each render their mutation error in-dialog',
  'plugins/atw/src/IncidentWorkspacePage.tsx':
    'inline alert above the header reading the in-place rename / case-reference error',
  'plugins/om/src/NodesPage.tsx':
    'inline Alert rendering the forget and refresh mutation errors',
  'plugins/om/src/components/ImportDialog.tsx':
    'in-dialog OmError rendering the trigger, confirm, resume and abandon mutation errors',
  'plugins/om/src/components/ReleaseDialog.tsx':
    'in-dialog OmError rendering the trigger, confirm, cancel, resume and abandon mutation errors',
  'plugins/om/src/components/FixElevationDialog.tsx':
    'in-dialog OmError rendering the trigger, resume and abandon mutation errors',
  'plugins/om/src/components/ConfigForm.tsx':
    'inline Alert rendering the update and reset mutation errors',
  'plugins/om/src/components/SyncButton.tsx':
    'inline Typography rendering the trigger mutation error beside the button',
  'plugins/om/src/inventoryHooks.ts':
    'exposes mutation error state, rendered as inline Alerts by NodesPage.tsx and ConfigForm.tsx',
  'plugins/om/src/BootstrapPage.tsx':
    'inline Alert on the Review step rendering the trigger mutation error',
  'plugins/om/src/components/RunProgress.tsx':
    'in-dialog Alert rendering the abort mutation error, above the button that fired it',
  'plugins/om/src/components/StorageKeyNotices.tsx':
    'notice-level OmError reading the confirm-replaced mutation error',
  'plugins/om/src/components/UninstallDialog.tsx':
    'in-dialog OmError rendering the trigger and confirm mutation errors',
  'plugins/om/src/components/InstallPbmDialog.tsx':
    'in-dialog OmError rendering the trigger mutation error and the refusal useOperationActions keeps',
  'plugins/om/src/components/UninstallPbmDialog.tsx':
    'in-dialog OmError rendering the trigger mutation error and the refusal useOperationActions keeps',
  'plugins/om/src/components/BackupSettingsDialog.tsx':
    'in-dialog OmError rendering the settings and storage mutation errors',
  'plugins/om/src/components/ConfigurePbmDialog.tsx':
    'in-dialog OmError rendering the trigger mutation error and the refusal useOperationActions keeps',
  'plugins/om/src/operationActions.ts':
    'returns the refused cancel, confirm, resume or abandon, which BackupOperation.tsx and the Install, Uninstall and ConfigurePbmDialog render as an in-dialog OmError',
  'plugins/om/src/components/RunBackupDialog.tsx':
    'in-dialog OmError rendering the trigger mutation error; BackupOperation.tsx renders the rest',
  'plugins/om/src/components/DeleteBackupDialog.tsx':
    'in-dialog OmError rendering the trigger mutation error; BackupOperation.tsx renders the rest',
  'plugins/om/src/components/BackupOperation.tsx':
    'in-dialog OmError rendering the refusal useOperationActions keeps',
  'plugins/om/src/components/AllowWritesDialog.tsx':
    'in-dialog OmError rendering the trigger and cancel mutation errors and the refusal useOperationActions keeps',
  'plugins/om/src/components/MarkRepairedDialog.tsx':
    'in-dialog OmError rendering the mutation error',
  'plugins/om/src/components/RestoreDialog.tsx':
    'in-dialog OmError rendering the check and restore mutation errors; the refusal of a later action too',
  'plugins/om/src/restoreHooks.ts':
    'returns the refused confirm, cancel, resume or abandon, which RestoreDialog.tsx renders as an in-dialog OmError',
  'plugins/om/src/BackupPoliciesPage.tsx':
    'in-dialog OmError rendering the delete mutation error; BackupPolicyDialog.tsx renders the save',
  'plugins/om/src/components/BackupPolicyDialog.tsx':
    'in-dialog OmError above the buttons rendering the preview and save mutation errors',
  'plugins/om/src/components/BackupScheduleDialog.tsx':
    'in-dialog OmError rendering the settings mutation error and, once the confirmation closes, the refused deletion',
  'plugins/om/src/components/BackupScheduleHold.tsx':
    'OmError below the hold rendering the resume mutation error, in BackupScheduleDialog.tsx and RestoreDialog.tsx',
  'plugins/om/src/ProjectsPage.tsx':
    'inline OmError rendering the create, rename and delete mutation errors',
};

// `useOperationActions` sends its callers' mutations, so a caller must show the refusal it returns.
const MUTATION_CALL = /\.(mutate|mutateAsync)\s*\(|\buseOperationActions\s*\(/;

function sourceFiles(dir: string, acc: string[] = []): string[] {
  for (const entry of readdirSync(dir)) {
    if (entry === 'node_modules' || entry === 'dist' || entry === '.turbo') {
      continue;
    }
    const full = path.join(dir, entry);
    if (statSync(full).isDirectory()) {
      sourceFiles(full, acc);
      continue;
    }
    if (!/\.tsx?$/.test(entry) || /\.(test|stories)\.tsx?$/.test(entry)) {
      continue;
    }
    acc.push(full);
  }
  return acc;
}

describe('mutation failure reporting', () => {
  it('every mutation call site reports its failures in-tree', () => {
    const unreported: string[] = [];
    const files = sourceFiles(PACKAGES_DIR);

    // A mis-resolved root would make the scan pass by finding nothing at all.
    // Assert a sentinel from each scanned package rather than a file count: the
    // count drifts with the repo and can be satisfied by the wrong tree.
    const sentinels = [
      path.join('extensions', 'framework', 'src', 'index.ts'),
      path.join('plugins', 'atw', 'src', 'AtwApp.tsx'),
    ];
    for (const sentinel of sentinels) {
      expect(
        files.some((file) => file.endsWith(sentinel)),
        `Scan rooted at ${PACKAGES_DIR} did not reach ${sentinel}.`
      ).toBe(true);
    }

    for (const file of files) {
      const source = readFileSync(file, 'utf8');
      if (!MUTATION_CALL.test(source)) {
        continue;
      }
      const relative = path
        .relative(PACKAGES_DIR, file)
        .split(path.sep)
        .join('/');
      if (relative in REPORTS_ITS_OWN_WAY) {
        continue;
      }
      if (PRIMITIVE_MARKERS.some((marker) => source.includes(marker))) {
        continue;
      }
      unreported.push(relative);
    }

    expect(
      unreported,
      [
        'These files fire a mutation but render no failure from PMM Extensions’ own component tree.',
        'Either report the error with ActionErrorAlert / useActionError (or mapSubmitError in a',
        'form), or add the file to REPORTS_ITS_OWN_WAY naming where its message is rendered.',
        'A toast alone does not count: a host embedding these packages is not guaranteed to',
        'mount a snackbar provider.',
      ].join(' ')
    ).toEqual([]);
  });

  it('the allowlist has no stale entries', () => {
    const stale = Object.keys(REPORTS_ITS_OWN_WAY).filter((relative) => {
      const full = path.join(PACKAGES_DIR, relative);
      try {
        return !MUTATION_CALL.test(readFileSync(full, 'utf8'));
      } catch {
        return true;
      }
    });

    expect(
      stale,
      'Allowlisted files that no longer fire a mutation; drop them.'
    ).toEqual([]);
  });
});
