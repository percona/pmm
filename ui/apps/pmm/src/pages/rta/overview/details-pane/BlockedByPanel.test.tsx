import { render, screen } from '@testing-library/react';
import { describe, it, expect } from 'vitest';
import { createTheme, ThemeProvider } from '@mui/material/styles';
import { BlockingTransaction, LockType } from 'types/rta.types';
import { ServiceType } from 'types/services.types';
import BlockedByPanel from './BlockedByPanel';
import { Messages } from './BlockedByPanel.messages';

// 409 sits idle in an open transaction and heads the chain; 412 is queued and waiting itself.
const IDLE_ROOT: BlockingTransaction = {
  blockingConnId: '409',
  blockingQuery: 'SELECT id,k FROM sbtest1 WHERE id=1 FOR UPDATE',
  blockingCommand: 'Sleep',
  blockingUsername: 'sbtest@172.17.0.1',
  waitDuration: '134s',
  blockerTransactionDuration: '154s',
  root: true,
};

const MIDDLE_OF_CHAIN: BlockingTransaction = {
  blockingConnId: '412',
  blockingQuery: 'UPDATE sbtest1 SET k=k+1 WHERE id=1',
  blockingCommand: 'Query',
  blockingUsername: 'sbtest@172.17.0.1',
  waitDuration: '120s',
  blockerTransactionDuration: '121s',
  root: false,
};

const renderPanel = (
  blockers: BlockingTransaction[],
  lockedTable = 'sbtest.sbtest1',
  lockedIndex = 'PRIMARY',
  lockType: LockType | undefined = LockType.row,
  requestedLockMode: string | undefined = 'X,REC_NOT_GAP',
  technology: ServiceType | undefined = ServiceType.mysql
) =>
  render(
    <ThemeProvider theme={createTheme({ palette: { mode: 'light' } })}>
      <BlockedByPanel
        blockers={blockers}
        lockedTable={lockedTable}
        lockedIndex={lockedIndex}
        lockType={lockType}
        requestedLockMode={requestedLockMode}
        technology={technology}
      />
    </ThemeProvider>
  );

// As QueryAndDetails renders a PostgreSQL row: lock facts come from the MySQL payload only.
const renderPostgreSQLPanel = (blockers: BlockingTransaction[]) =>
  render(
    <ThemeProvider theme={createTheme({ palette: { mode: 'light' } })}>
      <BlockedByPanel blockers={blockers} technology={ServiceType.posgresql} />
    </ThemeProvider>
  );

const PG_IDLE_ROOT: BlockingTransaction = {
  blockingConnId: '4472',
  blockingQuery: 'UPDATE rta_t SET v = v + 1 WHERE id = 1;',
  blockingCommand: 'idle in transaction',
  blockingUsername: 'app',
  waitDuration: '134s',
  blockerTransactionDuration: '154s',
  root: true,
};

// SHARED_READ heads the chain; the DDL wanting EXCLUSIVE is queued behind it, blocking the rest.
const MDL_ROOT: BlockingTransaction = {
  blockingConnId: '409',
  blockingQuery: 'SELECT COUNT(*) FROM sbtest2 WHERE id<10',
  blockingCommand: 'Sleep',
  blockingUsername: 'sbtest@172.17.0.1',
  blockerTransactionDuration: '154s',
  root: true,
  blockingLockMode: 'SHARED_READ',
};

const MDL_DDL: BlockingTransaction = {
  blockingConnId: '411',
  blockingQuery: 'ALTER TABLE sbtest2 ADD COLUMN c INT NULL',
  blockingCommand: 'Query',
  blockingUsername: 'sbtest@172.17.0.1',
  blockerTransactionDuration: '20s',
  root: false,
  blockingLockMode: 'SHARED_UPGRADABLE',
};

describe('BlockedByPanel', () => {
  it('names the blocking connection and how long the wait has run', () => {
    renderPanel([IDLE_ROOT]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      'Blocked by 409'
    );
    expect(screen.getByTestId('blocked-wait-duration')).toHaveTextContent(
      'waiting 2m 14s'
    );
  });

  it('explains that an idle blocker is not running the statement shown', () => {
    renderPanel([IDLE_ROOT]);

    expect(
      screen.getByText(/its open transaction still holds the lock/)
    ).toBeInTheDocument();
    expect(
      screen.getByText('Sleep · idle in transaction 2m 34s')
    ).toBeInTheDocument();
  });

  it('does not claim the statement shown took the lock', () => {
    // The lock may come from an earlier statement in the same transaction.
    renderPanel([IDLE_ROOT]);

    expect(screen.getByText(/ran this statement last/)).toHaveTextContent(
      /may come from an earlier statement/
    );
    expect(screen.queryByText(/statement that took/)).not.toBeInTheDocument();
  });

  it('omits the idle explanation for a blocker that is actually executing', () => {
    renderPanel([MIDDLE_OF_CHAIN]);

    expect(
      screen.queryByText(/its open transaction still holds the lock/)
    ).not.toBeInTheDocument();
    expect(
      screen.getByText('Query · transaction open 2m 1s')
    ).toBeInTheDocument();
  });

  it('leads with the head of the chain rather than the nearest blocker', () => {
    // Deliberately ordered with the non-root blocker first.
    renderPanel([MIDDLE_OF_CHAIN, IDLE_ROOT]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      'Blocked by 409'
    );
    expect(screen.getByText('1 more transaction ahead')).toBeInTheDocument();
    expect(screen.getByText('412')).toBeInTheDocument();
  });

  it('shows the state, transaction age and statement of each transaction ahead', () => {
    renderPanel([MIDDLE_OF_CHAIN, IDLE_ROOT]);

    const item = screen.getByTestId('blocker-list-item');
    expect(item).toHaveTextContent('412');
    expect(item).toHaveTextContent('Query · transaction open 2m 1s');
    expect(screen.getByTestId('blocker-list-query')).toHaveTextContent(
      'UPDATE sbtest1 SET k=k+1 WHERE id=1'
    );
  });

  it('names nobody when several blockers are all waiting themselves', () => {
    renderPanel([
      { ...MIDDLE_OF_CHAIN, root: false },
      { ...IDLE_ROOT, root: false },
    ]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      'Blocked by 2 transactions'
    );
  });

  it('treats blockers that are all waiting as a chain, not a cycle', () => {
    // InnoDB and MDL roll a real deadlock back at once, so this is a lock chain.
    renderPanel([
      { ...MIDDLE_OF_CHAIN, root: false },
      { ...IDLE_ROOT, root: false },
    ]);

    expect(screen.getByText('1 more transaction ahead')).toBeInTheDocument();
    expect(
      screen.getByText(/All 2 transactions that block this statement/)
    ).toBeInTheDocument();
    expect(screen.queryByText(/cycle/)).not.toBeInTheDocument();
  });

  it('names a lone blocker that is itself waiting and points along the chain', () => {
    // A blocks B, B blocks this statement: B is named, and its own row shows A.
    renderPanel([{ ...IDLE_ROOT, root: false }]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      /^Blocked by 409$/
    );
    expect(
      screen.getByText(/Connection 409 is itself waiting for a lock/)
    ).toBeInTheDocument();
    expect(screen.queryByText(/cycle/)).not.toBeInTheDocument();
  });

  it('refuses to name one culprit when several transactions are responsible', () => {
    renderPanel([
      { ...MIDDLE_OF_CHAIN, root: true },
      { ...IDLE_ROOT, root: true },
    ]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      'Blocked by 2 transactions'
    );
    expect(
      screen.getByText(
        /2 transactions hold locks that this statement waits for/
      )
    ).toBeInTheDocument();
  });

  it('renders the unknown-holder state when no blocker came with the snapshot', () => {
    renderPanel([]);

    expect(screen.getByTestId('blocked-by-panel')).toBeInTheDocument();
    expect(screen.getByText(/was not in this snapshot/)).toBeInTheDocument();
  });

  it('omits the wait duration rather than rendering a dangling label', () => {
    renderPanel([{ ...IDLE_ROOT, waitDuration: null }]);

    expect(
      screen.queryByTestId('blocked-wait-duration')
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/^waiting\s*$/)).not.toBeInTheDocument();
  });

  it('shows the contended table and index', () => {
    renderPanel([IDLE_ROOT]);

    expect(screen.getByText('sbtest.sbtest1')).toBeInTheDocument();
    expect(screen.getByText('PRIMARY')).toBeInTheDocument();
  });

  it('says which locking mechanism the statement is waiting on', () => {
    renderPanel([IDLE_ROOT]);

    expect(screen.getByText('Lock type')).toBeInTheDocument();
    expect(screen.getByText('Row lock (InnoDB)')).toBeInTheDocument();
  });

  it('shows the requested and held lock modes so a gap lock is distinguishable', () => {
    renderPanel([{ ...IDLE_ROOT, blockingLockMode: 'X,GAP' }]);

    expect(screen.getByText('Requested mode')).toBeInTheDocument();
    expect(screen.getByText('X,REC_NOT_GAP')).toBeInTheDocument();
    expect(screen.getByText("Blocker's mode")).toBeInTheDocument();
    expect(screen.getByText('X,GAP')).toBeInTheDocument();
  });

  it('labels a metadata lock as one and omits the index it has no meaning for', () => {
    // A metadata lock is taken on the table as a whole, so the agent sends no index.
    renderPanel(
      [MDL_ROOT],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'EXCLUSIVE'
    );

    expect(screen.getByText('Metadata lock (MDL)')).toBeInTheDocument();
    expect(screen.getByText('EXCLUSIVE')).toBeInTheDocument();
    expect(screen.queryByText('Locked index')).not.toBeInTheDocument();
  });

  it('words the remedy for a metadata lock rather than for a row lock', () => {
    renderPanel(
      [MDL_ROOT],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'EXCLUSIVE'
    );

    expect(
      screen.getByText(/holds a metadata lock on this table/)
    ).toBeInTheDocument();
  });

  it('shows what each queued transaction holds, not just its id', () => {
    renderPanel(
      [MDL_ROOT, MDL_DDL],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'SHARED_READ'
    );

    expect(screen.getByText('1 more transaction ahead')).toBeInTheDocument();
    expect(screen.getByText('SHARED_UPGRADABLE')).toBeInTheDocument();
  });

  it('renders no lock type row when the agent could not classify the wait', () => {
    // Not via renderPanel: its defaults would supply the values this case lacks.
    render(
      <ThemeProvider theme={createTheme({ palette: { mode: 'light' } })}>
        <BlockedByPanel blockers={[IDLE_ROOT]} lockedTable="sbtest.sbtest1" />
      </ThemeProvider>
    );

    expect(screen.queryByText('Lock type')).not.toBeInTheDocument();
    expect(screen.queryByText('Requested mode')).not.toBeInTheDocument();
    expect(screen.queryByText("Blocker's mode")).not.toBeInTheDocument();
  });

  it('does not pair the requested mode with one blocker when several are named', () => {
    renderPanel(
      [MDL_ROOT, { ...MDL_DDL, root: true, blockingLockMode: 'SHARED_WRITE' }],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'EXCLUSIVE'
    );

    expect(screen.getByText('Requested mode')).toBeInTheDocument();
    expect(screen.queryByText("Blocker's mode")).not.toBeInTheDocument();
    expect(screen.getByText('SHARED_WRITE')).toBeInTheDocument();
  });

  it('does show the held mode when exactly one transaction is named', () => {
    renderPanel(
      [MDL_ROOT],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'EXCLUSIVE'
    );

    expect(screen.getByText("Blocker's mode")).toBeInTheDocument();
    expect(screen.getByText('SHARED_READ')).toBeInTheDocument();
  });

  it('does not call an independent holder a transaction queued ahead', () => {
    renderPanel(
      [MDL_ROOT, { ...MDL_DDL, root: true, blockingLockMode: 'SHARED_WRITE' }],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'EXCLUSIVE'
    );

    expect(
      screen.getByText('1 more transaction holding it independently')
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/more transaction ahead/)
    ).not.toBeInTheDocument();
  });

  it('still calls a queued transaction queued', () => {
    renderPanel(
      [MDL_ROOT, MDL_DDL],
      'sbtest.sbtest2',
      '',
      LockType.metadata,
      'SHARED_READ'
    );

    expect(screen.getByText('1 more transaction ahead')).toBeInTheDocument();
    expect(
      screen.queryByText(/holding it independently/)
    ).not.toBeInTheDocument();
  });

  it('does not claim an open transaction when the holder has none', () => {
    // LOCK TABLES holds a metadata lock outside any transaction, so no duration is reported.
    renderPanel(
      [
        {
          ...MDL_ROOT,
          blockingQuery: 'LOCK TABLES rta_f WRITE',
          blockerTransactionDuration: null,
          blockingLockMode: 'SHARED_NO_READ_WRITE',
        },
      ],
      'sbtest.rta_f',
      '',
      LockType.metadata,
      'SHARED_READ'
    );

    expect(
      screen.getByText(/still holds the lock, for example after LOCK TABLES/)
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/its open transaction still holds the lock/)
    ).not.toBeInTheDocument();
  });

  it('does say a transaction is open when one is', () => {
    renderPanel([IDLE_ROOT]);

    expect(
      screen.getByText(/its open transaction still holds the lock/)
    ).toBeInTheDocument();
  });

  it('marks a blocker statement that MySQL cut short', () => {
    renderPanel([{ ...IDLE_ROOT, blockingQueryTruncated: true }]);

    expect(screen.getByTestId('blocker-query-truncated')).toBeInTheDocument();
  });

  it('does not mark a complete blocker statement', () => {
    renderPanel([IDLE_ROOT]);

    expect(
      screen.queryByTestId('blocker-query-truncated')
    ).not.toBeInTheDocument();
  });

  it('treats a PostgreSQL session idle in transaction as idle', () => {
    renderPostgreSQLPanel([PG_IDLE_ROOT]);

    // The transaction may also hold a session-level advisory lock, which outlives it.
    expect(
      screen.getByText(Messages.idleNoteTransactionPostgreSql)
    ).toBeInTheDocument();
    expect(screen.queryByText(Messages.idleNote)).not.toBeInTheDocument();
    expect(screen.getByText('idle in transaction 2m 34s')).toBeInTheDocument();
    expect(
      screen.getByText(Messages.resolveHintPostgreSql('4472'))
    ).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.resolveHint('4472'))
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText(Messages.titles.lockType)
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText(Messages.titles.lockedTable)
    ).not.toBeInTheDocument();
  });

  it('names the PostgreSQL session whose transaction the statement waits for, not the head of its chain', () => {
    // 4472 holds row 1; 4480 holds row 2 and waits for row 1; this statement waits for row 2, so for 4480.
    renderPostgreSQLPanel([
      PG_IDLE_ROOT,
      {
        ...PG_IDLE_ROOT,
        blockingConnId: '4480',
        blockingCommand: 'active',
        blockingQuery: 'UPDATE rta_t SET v = v + 1 WHERE id = 1;',
        root: false,
        awaited: true,
      },
    ]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      /^Blocked by 4480$/
    );
    expect(screen.getByText(Messages.otherBlockers(1))).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.otherRootBlockers(1))
    ).not.toBeInTheDocument();
    expect(
      screen.getByText(Messages.resolveHintWaiting('4480'))
    ).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.resolveHintPostgreSql('4472'))
    ).not.toBeInTheDocument();
  });

  it('names the head of a PostgreSQL lock queue', () => {
    // 4480 is only ahead of this statement in the queue for the row 4472 holds.
    renderPostgreSQLPanel([
      PG_IDLE_ROOT,
      {
        ...PG_IDLE_ROOT,
        blockingConnId: '4480',
        blockingCommand: 'active',
        root: false,
      },
    ]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      /^Blocked by 4472$/
    );
    expect(screen.getByText(Messages.otherBlockers(1))).toBeInTheDocument();
    expect(
      screen.getByText(Messages.resolveHintPostgreSql('4472'))
    ).toBeInTheDocument();
  });

  it('names both lock scopes for an active PostgreSQL blocker', () => {
    renderPostgreSQLPanel([
      {
        ...PG_IDLE_ROOT,
        blockingCommand: 'active',
        blockingQuery: 'UPDATE rta_t SET v = v + 1 WHERE id = 1;',
      },
    ]);

    expect(
      screen.getByText(Messages.resolveHintPostgreSql('4472'))
    ).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.resolveHint('4472'))
    ).not.toBeInTheDocument();
  });

  it('treats an idle PostgreSQL session outside a transaction as idle', () => {
    // A session-level advisory lock outlives the statement and has no transaction.
    renderPostgreSQLPanel([
      {
        ...PG_IDLE_ROOT,
        blockingCommand: 'idle',
        blockingQuery: 'SELECT pg_advisory_lock(42);',
        blockerTransactionDuration: undefined,
      },
    ]);

    expect(screen.getByText(Messages.idleNoteSessionLock)).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.idleNoteNoTransaction)
    ).not.toBeInTheDocument();
    expect(screen.getByText('idle')).toBeInTheDocument();
    expect(
      screen.getByText(Messages.resolveHintSessionLock('4472'))
    ).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.resolveHint('4472'))
    ).not.toBeInTheDocument();
  });

  it('points to pg_prepared_xacts for a prepared transaction instead of connection 0', () => {
    renderPostgreSQLPanel([
      {
        blockingConnId: '0',
        blockingQuery: '',
        blockingCommand: 'prepared transaction',
        blockingUsername: '',
        waitDuration: '12s',
        root: true,
      },
    ]);

    expect(screen.getByTestId('blocked-by-heading')).toHaveTextContent(
      Messages.blockedByPrepared
    );
    expect(screen.getByTestId('blocker-query-unavailable')).toHaveTextContent(
      Messages.noStatementPrepared
    );
    expect(screen.getByText(Messages.resolveHintPrepared)).toBeInTheDocument();
    expect(
      screen.queryByText(Messages.resolveHint('0'))
    ).not.toBeInTheDocument();
  });

  it('does not suggest a MySQL consumer for a PostgreSQL blocker without a statement', () => {
    renderPostgreSQLPanel([{ ...PG_IDLE_ROOT, blockingQuery: '' }]);

    expect(screen.getByTestId('blocker-query-unavailable')).toHaveTextContent(
      Messages.noStatement
    );
  });

  it('says an idle blocker has no current statement instead of leaving it blank', () => {
    renderPanel([{ ...IDLE_ROOT, blockingQuery: '' }]);

    expect(screen.queryByTestId('blocker-query')).not.toBeInTheDocument();
    expect(screen.getByTestId('blocker-query-unavailable')).toHaveTextContent(
      'No current statement: the connection is idle in a transaction'
    );
  });

  it('does not claim an open transaction for an idle blocker without one', () => {
    renderPanel([
      {
        ...IDLE_ROOT,
        blockingQuery: '',
        blockerTransactionDuration: undefined,
      },
    ]);

    expect(screen.getByTestId('blocker-query-unavailable')).toHaveTextContent(
      'No current statement: the connection is idle,'
    );
  });

  it('does not call an executing blocker without a statement idle', () => {
    renderPanel([{ ...MIDDLE_OF_CHAIN, blockingQuery: '', root: true }]);

    expect(
      screen.getByTestId('blocker-query-unavailable')
    ).not.toHaveTextContent(/idle/);
  });
});
