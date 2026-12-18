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

import '@testing-library/jest-dom/vitest';
import { afterEach, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import { auth } from './auth';

vi.mock('@pmm-extensions/api', async (importOriginal) => {
  const { auth: state } = await import('./auth');
  return {
    ...(await importOriginal<typeof import('@pmm-extensions/api')>()),
    useAuth: () => ({
      isAdmin: state.canMutate,
      isEditor: state.isEditor,
      canMutate: state.canMutate,
    }),
  };
});

afterEach(() => {
  cleanup();
  auth.canMutate = true;
  auth.isEditor = true;
  // The Fleet tables keep grouping and column choices; one test's must not leak.
  sessionStorage.clear();
  localStorage.clear();
});
