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
import {
  Fragment,
  createContext,
  useCallback,
  useContext,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';

interface RowDialog {
  open: (dialog: ReactNode) => void;
  close: () => void;
}

const RowDialogContext = createContext<RowDialog | null>(null);

/**
 * Renders the dialog a table cell opens outside the table, which remounts a row's
 * cells when a re-sort moves the row.
 */
export const RowDialogHost = ({ children }: { children: ReactNode }) => {
  const [shown, setShown] = useState<{ id: number; dialog: ReactNode } | null>(
    null
  );
  const opened = useRef(0);
  const open = useCallback((dialog: ReactNode) => {
    opened.current += 1;
    setShown({ id: opened.current, dialog });
  }, []);
  const close = useCallback(() => setShown(null), []);
  const value = useMemo(() => ({ open, close }), [open, close]);
  return (
    <RowDialogContext.Provider value={value}>
      {children}
      {shown && <Fragment key={shown.id}>{shown.dialog}</Fragment>}
    </RowDialogContext.Provider>
  );
};

/** Opens and closes the dialog of the nearest {@link RowDialogHost}. */
export const useRowDialog = (): RowDialog => {
  const host = useContext(RowDialogContext);
  if (!host) {
    throw new Error('useRowDialog needs a RowDialogHost');
  }
  return host;
};
