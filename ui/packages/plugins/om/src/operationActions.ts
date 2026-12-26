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

import { useRef, useState } from 'react';
import type {
  OperationAction,
  useAbandonOperation,
  useCancelOperation,
  useConfirmOperation,
  useResumeOperation,
} from './operationHooks';
import type { OmOperation, OmOperationStatus } from './types';

type OperationVerb = 'confirm' | 'cancel' | 'resume' | 'abandon';

type OperationMutation = Pick<
  ReturnType<
    | typeof useConfirmOperation
    | typeof useCancelOperation
    | typeof useResumeOperation
    | typeof useAbandonOperation
  >,
  'mutate'
>;

interface Refusal {
  verb: OperationVerb;
  message: string;
  /** The operation the action was sent for, as it stood then. */
  operationId: string;
  version: number;
  status: OmOperationStatus;
  /** Where the first change after the refusal brought the operation. */
  movedTo?: { version: number; status: OmOperationStatus };
}

/** The status an action asks for, where reaching it makes a refusal moot. */
const ASKED_STATUS: Partial<Record<OperationVerb, OmOperationStatus>> = {
  cancel: 'cancelled',
  abandon: 'abandoned',
};

// Queued and running look the same to the reader, so a move between them is no change.
const shownStatus = ({ status }: OmOperation): OmOperationStatus =>
  status === 'queued' ? 'running' : status;

/**
 * Sends an operation's actions and keeps the latest refusal: through the first change after it, until the next status
 * change after that, a new failure or the next action, and never on an operation that succeeded or ended as asked.
 */
export const useOperationActions = (operation: OmOperation | undefined) => {
  const [refusal, setRefusal] = useState<Refusal | null>(null);
  const latestAct = useRef(0);
  const status = operation && shownStatus(operation);

  if (refusal && operation && status) {
    if (
      operation.id !== refusal.operationId ||
      (refusal.movedTo &&
        (refusal.movedTo.status !== status ||
          (status === 'failed' && operation.version > refusal.movedTo.version)))
    ) {
      setRefusal(null);
    } else if (
      !refusal.movedTo &&
      (operation.version !== refusal.version || status !== refusal.status)
    ) {
      setRefusal({
        ...refusal,
        movedTo: { version: operation.version, status },
      });
    }
  }

  const act = (
    verb: OperationVerb,
    mutation: OperationMutation,
    {
      onSuccess,
      onRefused,
      extra,
    }: {
      onSuccess?: () => void;
      onRefused?: () => void;
      /** What the action carries beside the operation and its version. */
      extra?: Omit<OperationAction, 'operationId' | 'version'>;
    } = {}
  ) => {
    if (!operation) {
      return;
    }
    latestAct.current += 1;
    const thisAct = latestAct.current;
    setRefusal(null);
    mutation.mutate(
      { ...extra, operationId: operation.id, version: operation.version },
      {
        onSuccess,
        onError: (error) => {
          // An action sent since then has its own answer.
          if (thisAct === latestAct.current) {
            setRefusal({
              verb,
              message: error.message,
              operationId: operation.id,
              version: operation.version,
              status: shownStatus(operation),
            });
          }
          onRefused?.();
        },
      }
    );
  };

  const moot =
    status === 'succeeded' ||
    (refusal !== null && status === ASKED_STATUS[refusal.verb]);
  return { act, refused: moot ? null : refusal };
};
