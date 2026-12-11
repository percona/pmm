import type { DataAction } from 'types/aiControlPlane.types';
import type { AuditRow } from 'types/aiGovernance.types';
import { Messages as DataMessages } from '../data/data.messages';
import { stripSqlTags } from '../shared/format';
import { actionLabel, resultLabel, summarizeDetail } from './audit.utils';

export type TrailType = 'data' | 'change';

/** One line of the audit trail: a data action an agent ran, or a change to an agent or to PMM's AI settings. */
export type TrailRow = {
  key: string;
  /** Unix time in milliseconds. */
  time: number;
  agent: string;
  /** Who the agent acted for (data), or who made the change. */
  person: string;
  /** The value the Action filter matches. */
  actionKey: string;
  search: string;
} & ({ type: 'data'; data: DataAction } | { type: 'change'; change: AuditRow });

// The audit log records every database tool call too; the data actions already show each one with its decision.
const DATA_ACTION = 'mcp.call';

export const dataActionKey = (kind: string) => `data:${kind}`;

export const toTrailRows = (
  actions: DataAction[],
  audit: AuditRow[]
): TrailRow[] =>
  [
    ...actions.map(
      (a, i): TrailRow => ({
        type: 'data',
        data: a,
        key: `data-${a.time}-${a.agent}-${i}`,
        time: a.time,
        agent: a.agent,
        person: a.actingFor,
        actionKey: dataActionKey(a.kind),
        search: [
          stripSqlTags(a.statement),
          a.tool,
          a.database,
          DataMessages.decision[a.decision],
        ]
          .join(' ')
          .toLowerCase(),
      })
    ),
    ...audit
      .filter((r) => r.action !== DATA_ACTION)
      .map(
        (r, i): TrailRow => ({
          type: 'change',
          change: r,
          key: `change-${r.ts}-${r.action}-${i}`,
          time: r.ts * 1000,
          agent: r.agent,
          person: r.actor,
          actionKey: r.action,
          search: [
            summarizeDetail(r.detail),
            r.detail,
            r.tool,
            actionLabel(r.action),
            resultLabel(r.result),
          ]
            .join(' ')
            .toLowerCase(),
        })
      ),
  ].sort((a, b) => b.time - a.time);

export interface TrailFilter {
  type: TrailType | '';
  sinceMs: number;
  agent: string;
  action: string;
  person: string;
  query: string;
}

export const filterTrail = (rows: TrailRow[], f: TrailFilter): TrailRow[] =>
  rows.filter(
    (r) =>
      r.time >= f.sinceMs &&
      (!f.type || r.type === f.type) &&
      (!f.agent || r.agent === f.agent) &&
      (!f.action || r.actionKey === f.action) &&
      (!f.person || r.person === f.person) &&
      (!f.query || r.search.includes(f.query.toLowerCase()))
  );
