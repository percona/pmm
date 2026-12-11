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
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { SnackbarProvider } from 'notistack';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { browserTimezone } from '@pmm-extensions/framework';
import { OmApiError } from '../src/api';
import { NodesPage } from '../src/NodesPage';
import { ADMIN_REQUIRED } from '../src/components/AdminAction';
import { asReadOnlyReader } from './auth';
import type { OmInventoryHost, OmInventoryRun } from '../src/types';

const {
  useOmInventoryHosts,
  useRefreshInventory,
  useIsEstateRefreshing,
  useForgetHost,
  useOmBootstrapRuns,
  useActiveInventoryRun,
  scanHistory,
} = vi.hoisted(() => ({
  useOmInventoryHosts: vi.fn(),
  useRefreshInventory: vi.fn(),
  useIsEstateRefreshing: vi.fn(),
  useForgetHost: vi.fn(),
  useOmBootstrapRuns: vi.fn(),
  useActiveInventoryRun: vi.fn(),
  // The runs useIsScanHeld reads; the rule over them is the real one.
  scanHistory: { runs: [] as OmInventoryRun[] },
}));

vi.mock('../src/inventoryHooks', async () => {
  const { isScanHeld } = await import('../src/inventory');
  return {
    useOmInventoryHosts,
    useRefreshInventory,
    useIsEstateRefreshing,
    useIsScanHeld: (requesting?: boolean) => (wanted: string[]) =>
      isScanHeld(scanHistory.runs, wanted, requesting),
    useForgetHost,
    useOmBootstrapRuns,
    useActiveInventoryRun,
    useScanInFlight: () => ({ run: undefined, expectedSeconds: null }),
  };
});

const host = (overrides: Partial<OmInventoryHost> = {}): OmInventoryHost => ({
  node_id: 'node-1',
  name: 'node00',
  address: '10.0.0.1',
  services: [],
  unregistered_mongods: [],
  automation_eligible: true,
  automation_blocked_reasons: [],
  automation_blocked_by_design: false,
  is_pmm_server_node: false,
  supported_mongodb_versions: ['7.0', '8.0'],
  pmm_agent_connected: true,
  executor: { registered: true, reachable: true, driver_healthy: true },
  observed: {},
  freshness: {
    consecutive_failures: 0,
    last_success_at: '2026-10-06T09:00:00Z',
  },
  ...overrides,
});

const forgetOne = vi.fn();

/** Where the page has sent the router: its own filter, or the install wizard. */
const LocationProbe = () => {
  const { pathname, search } = useLocation();
  return <output data-testid="location">{`${pathname}${search}`}</output>;
};

const currentLocation = () => screen.getByTestId('location').textContent;

const renderPage = (hosts: OmInventoryHost[] = [host()], route = '/') => {
  useOmInventoryHosts.mockReturnValue({
    data: hosts,
    isPending: false,
    isError: false,
  });
  return render(
    <SnackbarProvider>
      <MemoryRouter initialEntries={[route]}>
        <NodesPage />
        <LocationProbe />
      </MemoryRouter>
    </SnackbarProvider>
  );
};

const rowFor = (name: string) =>
  screen
    .getAllByRole('row')
    .find((row) => within(row).queryByText(name)) as HTMLElement;

const openRowMenu = (name: string) =>
  fireEvent.click(
    within(rowFor(name)).getByRole('button', { name: /More actions/ })
  );

const openRemoveDialog = async (name: string) => {
  openRowMenu(name);
  fireEvent.click(
    screen.getByRole('menuitem', { name: 'Remove duplicate entry' })
  );
  return screen.findByRole('dialog');
};

/**
 * The bulk Install button in the page header.
 *
 * Found by *not* being inside a row: it carries the same accessible name as the
 * per-row button, so `getByRole` would be ambiguous. Its tooltip is read off the
 * wrapper span rather than the button, because a disabled MUI button fires no
 * pointer events - which is why that span exists in the first place.
 */
const bulkInstall = () =>
  screen
    .getAllByRole('button', { name: 'Install MongoDB' })
    .find((button) => !button.closest('tr')) as HTMLElement;

const selectRows = (...names: string[]) => {
  for (const name of names) {
    fireEvent.click(within(rowFor(name)).getByRole('checkbox'));
  }
};

describe('NodesPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useRefreshInventory.mockReturnValue({
      refreshAll: vi.fn(),
      refreshHosts: vi.fn(),
      isPending: false,
      isError: false,
    });
    useIsEstateRefreshing.mockReturnValue(false);
    scanHistory.runs = [];
    useActiveInventoryRun.mockReturnValue({ run: undefined, updatedAt: 0 });
    useForgetHost.mockReturnValue({ mutateAsync: forgetOne, isPending: false });
    useOmBootstrapRuns.mockReturnValue({ data: [] });
    forgetOne.mockResolvedValue(undefined);
  });

  // The row's daily actions stay on the row. Forget does not, because three text
  // buttons did not fit the width the page gets - see the overflow menu's own
  // comment. These two assertions are a pair: the first says what is reachable in
  // one click, the second that the destructive one is not.
  it('keeps Scan and Install MongoDB on the row', () => {
    renderPage();

    const row = rowFor('node00');
    expect(
      within(row).getByRole('button', { name: 'Scan' })
    ).toBeInTheDocument();
    expect(
      within(row).getByRole('button', { name: 'Install MongoDB' })
    ).toBeInTheDocument();
  });

  it('offers removal only once the row menu is opened', () => {
    renderPage();

    expect(screen.queryByText('Remove duplicate entry')).toBeNull();
    openRowMenu('node00');

    expect(
      screen.getByRole('menuitem', { name: 'Remove duplicate entry' })
    ).toBeInTheDocument();
  });

  // The whole point of the menu move was that removal stayed reachable, not that it
  // went away. This walks the path a user now takes: menu, item, confirm dialog,
  // confirm - and asserts the mutation is actually called with the node.
  it('reaches the confirm dialog from the menu, and removes on confirm', async () => {
    renderPage();

    const dialog = await openRemoveDialog('node00');
    expect(dialog).toHaveTextContent('Remove the entry for node00?');

    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Remove entry' })
    );

    await waitFor(() => expect(forgetOne).toHaveBeenCalledWith('node-1'));
  });

  // Plain words, the loss stated outright, and the confirm carrying the weight: a
  // removal that comes back on the next scan is housekeeping, not a red alert.
  it('says the scan history is lost, and makes confirm the primary button', async () => {
    renderPage([
      host({
        services: [
          { service_id: 's1' } as OmInventoryHost['services'][number],
          { service_id: 's2' } as OmInventoryHost['services'][number],
        ],
      }),
    ]);

    const dialog = await openRemoveDialog('node00');
    expect(dialog).toHaveTextContent('scan history is deleted permanently');
    expect(dialog).toHaveTextContent('the 2 services that Operations recorded');
    expect(dialog).toHaveTextContent('comes back on the next scan');
    expect(dialog).not.toHaveTextContent(/row\(s\)|Operations row/);

    const confirm = within(dialog).getByRole('button', {
      name: 'Remove entry',
    });
    expect(confirm).toHaveClass('MuiButton-contained');
    expect(confirm).not.toHaveClass('MuiButton-colorError');
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveClass(
      'MuiButton-text'
    );
  });

  it('reports what was removed, and that the node comes back', async () => {
    renderPage();

    const dialog = await openRemoveDialog('node00');
    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Remove entry' })
    );

    expect(
      await screen.findByText(
        'Removed node00 from Operations. If PMM still monitors it, it comes back on the next scan and is counted again.'
      )
    ).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  });

  // A partial failure keeps the dialog open with the failure named, and claims
  // nothing: a success message over a node that is still there would be a lie.
  it('reports nothing while a removal has failed', async () => {
    forgetOne.mockRejectedValueOnce(new Error('boom'));
    renderPage();

    const dialog = await openRemoveDialog('node00');
    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Remove entry' })
    );

    expect(await within(dialog).findByText('node00: boom')).toBeInTheDocument();
    expect(screen.queryByText(/^Removed /)).toBeNull();
  });

  it('removes several selected nodes from one neutral bulk action', async () => {
    renderPage([
      host(),
      host({ node_id: 'node-2', name: 'node01', address: '10.0.0.2' }),
    ]);

    fireEvent.click(
      within(rowFor('node00')).getByRole('checkbox', { name: /select row/i })
    );
    fireEvent.click(
      within(rowFor('node01')).getByRole('checkbox', { name: /select row/i })
    );
    const bulk = screen.getByRole('button', {
      name: 'Remove duplicate entries',
    });
    expect(bulk).not.toHaveClass('MuiButton-colorError');
    fireEvent.click(bulk);

    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Remove the entries for 2 nodes?');
    fireEvent.click(
      within(dialog).getByRole('button', { name: 'Remove entries' })
    );

    await waitFor(() => expect(forgetOne).toHaveBeenCalledTimes(2));
    expect(
      await screen.findByText(
        'Removed 2 nodes from Operations. Any that PMM still monitors come back on the next scan and are counted again.'
      )
    ).toBeInTheDocument();
  });

  it('closes the dialog without removing anything when cancelled', async () => {
    renderPage();

    fireEvent.click(
      within(await openRemoveDialog('node00')).getByRole('button', {
        name: 'Cancel',
      })
    );

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(forgetOne).not.toHaveBeenCalled();
    expect(screen.queryByText(/^Removed /)).toBeNull();
  });

  // Two kinds of ineligible, and telling them apart is the whole point: a healthy
  // replica-set member is not a node that needs attention, it is one Operations
  // deliberately leaves alone. Conflating them put an amber warning on every
  // working cluster.
  it('says a node is not a target when the block is by design', () => {
    renderPage([
      host({
        automation_eligible: false,
        automation_blocked_by_design: true,
        automation_blocked_reasons: [
          'a MongoDB service is already registered on this node',
        ],
      }),
    ]);

    const row = rowFor('node00');
    expect(within(row).getByText('Not a target')).toBeInTheDocument();
    expect(within(row).queryByText('Needs attention')).toBeNull();
  });

  it('still says needs attention when the block is a fault', () => {
    renderPage([
      host({
        automation_eligible: false,
        automation_blocked_by_design: false,
        automation_blocked_reasons: [
          'host is not reachable by the Nomad client',
        ],
      }),
    ]);

    const row = rowFor('node00');
    expect(within(row).getByText('Needs attention')).toBeInTheDocument();
    expect(within(row).queryByText('Not a target')).toBeNull();
  });

  // A node Operations cannot act on must not offer the action that would fail.
  it('disables Install MongoDB on a node that is not eligible', () => {
    renderPage([
      host({
        automation_eligible: false,
        automation_blocked_reasons: [
          'PMM-Client is not installed or not connected',
        ],
      }),
    ]);

    expect(
      within(rowFor('node00')).getByRole('button', { name: 'Install MongoDB' })
    ).toBeDisabled();
  });

  // PMM Server's own node gets no actions menu at all. Forget there would clear
  // Operations' record of the machine PMM runs on, the next scan would put it
  // straight back, and in between the fleet would be wrong - so there is nothing
  // for the menu to hold. P1 names Forget alongside Install for this row.
  it('offers no row actions menu on the PMM Server node', () => {
    renderPage([
      host({
        name: 'pmm-server',
        is_pmm_server_node: true,
        automation_eligible: false,
        automation_blocked_by_design: true,
        automation_blocked_reasons: [
          'this is the node PMM Server itself runs on, which Operations never installs onto',
        ],
      }),
    ]);

    const row = rowFor('pmm-server');
    expect(
      within(row).queryByRole('button', { name: /More actions/ })
    ).toBeNull();
    expect(screen.queryByText('Remove duplicate entry')).toBeNull();
  });

  // Any other node keeps it, including one blocked by design: a registered
  // replica-set member is not a target for an install, but forgetting it is a
  // perfectly reasonable thing to want. This is why is_pmm_server_node is its own
  // field rather than read off automation_blocked_by_design.
  it('keeps the row actions menu on a node blocked by design that is not PMM Server', () => {
    renderPage([
      host({
        name: 'member00',
        automation_eligible: false,
        automation_blocked_by_design: true,
        automation_blocked_reasons: [
          'a MongoDB service is already registered on this node',
        ],
      }),
    ]);

    expect(
      within(rowFor('member00')).getByRole('button', { name: /More actions/ })
    ).toBeInTheDocument();
  });

  // The bulk button's tooltip has to give the reason, not only the remedy (P7).
  // Two counts are refused for unrelated reasons and a single sentence would state
  // something false about MongoDB, so these two assertions are a pair: the first
  // checks the majority rule is taught, the second that it is *not* claimed when it
  // does not apply.
  it('explains the majority rule when exactly two nodes are selected', async () => {
    renderPage([
      host({ node_id: 'n1', name: 'node00' }),
      host({ node_id: 'n2', name: 'node01' }),
    ]);

    selectRows('node00', 'node01');
    fireEvent.mouseOver(bulkInstall().parentElement as HTMLElement);

    const title = await screen.findByRole('tooltip');
    expect(title.textContent).toMatch(/cannot form a majority/i);
    expect(title.textContent).toMatch(/Select one node, or three/i);
  });

  it('blames this preview, not MongoDB, when more than three are selected', async () => {
    renderPage([
      host({ node_id: 'n1', name: 'node00' }),
      host({ node_id: 'n2', name: 'node01' }),
      host({ node_id: 'n3', name: 'node02' }),
      host({ node_id: 'n4', name: 'node03' }),
    ]);

    selectRows('node00', 'node01', 'node02', 'node03');
    fireEvent.mouseOver(bulkInstall().parentElement as HTMLElement);

    const title = await screen.findByRole('tooltip');
    expect(title.textContent).toMatch(/This preview installs/i);
    expect(title.textContent).toMatch(/MongoDB itself supports larger sets/i);
    expect(title.textContent).not.toMatch(/majority/i);
  });

  // Task 6 / F7. Forget is housekeeping, but running it against a node an install
  // is mid-way through would clear the record of the machine being changed. The
  // tooltip is asserted to be the Install button's own wording, not a lookalike:
  // the point of Forget explaining itself is that it matches the other controls.
  it('disables Remove duplicate entry, with the install reason, while a node is mid-install', async () => {
    useOmBootstrapRuns.mockReturnValue({
      data: [{ status: 'running', hosts: [{ host: 'exec-1' }] }],
    });
    renderPage([host({ name: 'node00', executor_host: 'exec-1' })]);

    openRowMenu('node00');

    const forget = screen.getByRole('menuitem', {
      name: 'Remove duplicate entry',
    });
    expect(forget).toHaveAttribute('aria-disabled', 'true');

    fireEvent.mouseOver(forget.parentElement as HTMLElement);
    expect((await screen.findByRole('tooltip')).textContent).toBe(
      'Already part of an install in progress.'
    );
  });

  it('says why a node mid-install cannot be selected', async () => {
    useOmBootstrapRuns.mockReturnValue({
      data: [{ status: 'running', hosts: [{ host: 'exec-1' }] }],
    });
    renderPage([host({ name: 'node00', executor_host: 'exec-1' })]);

    const checkbox = within(rowFor('node00')).getByRole('checkbox', {
      name: 'Toggle select row',
    });
    expect(checkbox).toBeDisabled();
    expect(checkbox).toHaveAccessibleDescription(
      'Already part of an install in progress.'
    );

    fireEvent.mouseOver(checkbox.closest('span.MuiBox-root') as HTMLElement);
    expect((await screen.findByRole('tooltip')).textContent).toBe(
      'Already part of an install in progress.'
    );
  });

  // The other half of the pair: an idle node's Forget still works, and carries no
  // tooltip at all rather than an empty one.
  it('leaves Remove duplicate entry usable on a node with no install running', () => {
    renderPage([host({ name: 'node00', executor_host: 'exec-1' })]);

    openRowMenu('node00');

    const forget = screen.getByRole('menuitem', {
      name: 'Remove duplicate entry',
    });
    expect(forget).not.toHaveAttribute('aria-disabled', 'true');
  });

  // The destination for P6's "link to the scan result". An error elsewhere names a
  // node; following it has to land on that node's row, not on a fleet the reader then
  // has to search by hand.
  it('focuses the node named in ?node=', () => {
    renderPage(
      [
        host({ node_id: 'n1', name: 'node00' }),
        host({ node_id: 'n2', name: 'node01' }),
      ],
      '/?node=node01'
    );

    expect(screen.getByText('node01')).toBeInTheDocument();
    expect(screen.queryByText('node00')).toBeNull();
  });

  it('shows the whole fleet when no node is named', () => {
    renderPage([
      host({ node_id: 'n1', name: 'node00' }),
      host({ node_id: 'n2', name: 'node01' }),
    ]);

    expect(screen.getByText('node00')).toBeInTheDocument();
    expect(screen.getByText('node01')).toBeInTheDocument();
  });

  it('searches node names, and addresses while shown, by substring', async () => {
    renderPage(
      [
        host({
          node_id: 'n1',
          name: 'sharded-cluster-cfg01',
          address: '10.0.0.1',
        }),
        host({
          node_id: 'n2',
          name: 'sharded-cluster-mongos01',
          address: '10.0.0.2',
        }),
        host({
          node_id: 'n3',
          name: 'sharded-cluster-shard00svr1',
          address: '10.0.0.3',
        }),
        host({
          node_id: 'n4',
          name: 'sharded-cluster-shard01svr0',
          address: '10.0.0.4',
        }),
        host({ node_id: 'node-9', name: 'rs-node', address: '10.0.1.5' }),
        host({ node_id: 'n6', name: 'arbiter', address: '10.0.0.9' }),
      ],
      '/?node=shard01'
    );
    const shown = () =>
      ['cfg01', 'mongos01', 'shard00svr1', 'shard01svr0']
        .map((suffix) => `sharded-cluster-${suffix}`)
        .concat('rs-node', 'arbiter')
        .filter((name) => screen.queryByText(name));

    expect(shown()).toEqual(['sharded-cluster-shard01svr0']);

    // Every address holds a 0, but Address is hidden, so only the names count.
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Search name or address' }),
      { target: { value: '0' } }
    );
    await waitFor(() =>
      expect(shown()).toEqual([
        'sharded-cluster-cfg01',
        'sharded-cluster-mongos01',
        'sharded-cluster-shard00svr1',
        'sharded-cluster-shard01svr0',
      ])
    );

    // The only 9 in rs-node is in its node ID, which is not searched.
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Search name or address' }),
      { target: { value: '9' } }
    );
    await waitFor(() => expect(shown()).toEqual([]));

    fireEvent.click(screen.getByRole('button', { name: 'Show/Hide columns' }));
    fireEvent.click(within(screen.getByRole('menu')).getByLabelText('Address'));
    await waitFor(() => expect(shown()).toEqual(['arbiter']));
  });

  it('leaves a selected node the search hides out of the bulk actions', async () => {
    const refreshHosts = vi.fn();
    useRefreshInventory.mockReturnValue({
      refreshAll: vi.fn(),
      refreshHosts,
      isPending: false,
      isError: false,
    });
    renderPage([
      host({ node_id: 'n1', name: 'shard-01' }),
      host({ node_id: 'n2', name: 'shard01' }),
    ]);
    selectRows('shard-01', 'shard01');

    fireEvent.click(screen.getByRole('button', { name: 'Show/Hide search' }));
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Search name or address' }),
      { target: { value: 'shard01' } }
    );
    await waitFor(() => expect(screen.queryByText('shard-01')).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: 'Scan selected' }));

    expect(refreshHosts).toHaveBeenCalledWith(['n2']);
  });

  // PMM Extensions refuses a scan that overlaps a running one, and a scan of every
  // node while any scan runs, so only those are disabled.
  describe('while a scan runs', () => {
    const fleet3 = () => [
      host({ node_id: 'n1', name: 'node00' }),
      host({ node_id: 'n2', name: 'node01' }),
      host({ node_id: 'n3', name: 'node02' }),
    ];
    const hold = (...scopes: string[][]) => {
      useIsEstateRefreshing.mockReturnValue(true);
      scanHistory.runs = scopes.map(
        (scope) =>
          ({
            run_id: scope.join(),
            status: 'RUN_STATUS_RUNNING',
            scope,
          }) as OmInventoryRun
      );
    };
    const rowScan = (name: string) =>
      within(rowFor(name)).getByRole('button', { name: 'Scan' });
    const scanSelected = () =>
      screen.getByRole('button', { name: 'Scan selected' });

    it('disables Scan only on the nodes the scans hold', async () => {
      hold(['n1'], ['n3']);
      renderPage(fleet3());

      expect(rowScan('node00')).toBeDisabled();
      expect(rowScan('node01')).toBeEnabled();
      expect(rowScan('node02')).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Scanning…' })).toBeDisabled();
      fireEvent.mouseOver(rowScan('node00').parentElement as HTMLElement);
      expect(await screen.findByRole('tooltip')).toHaveTextContent(
        'A scan of this node is already running.'
      );
    });

    it('disables every Scan during a scan of every node', () => {
      hold([]);
      renderPage(fleet3());

      for (const name of ['node00', 'node01', 'node02']) {
        expect(rowScan(name)).toBeDisabled();
      }
    });

    it('disables Scan selected once a selected node is held', () => {
      hold(['n2']);
      renderPage(fleet3());

      selectRows('node00', 'node02');
      expect(scanSelected()).toBeEnabled();
      selectRows('node01');
      expect(scanSelected()).toBeDisabled();
    });

    // They share one mutation, whose error and state follow only the last request.
    it('holds every Scan while a scan request is still being sent, and says so', async () => {
      useRefreshInventory.mockReturnValue({
        refreshAll: vi.fn(),
        refreshHosts: vi.fn(),
        isPending: true,
        isError: false,
        variables: ['n2'],
      });
      renderPage(fleet3());

      expect(rowScan('node00')).toBeDisabled();
      expect(screen.getByRole('button', { name: 'Scan all' })).toBeDisabled();
      fireEvent.mouseOver(rowScan('node00').parentElement as HTMLElement);
      expect(await screen.findByRole('tooltip')).toHaveTextContent(
        'A scan request is being sent.'
      );
    });

    it('says why Scan all is disabled, while sending and while a scan runs', async () => {
      useRefreshInventory.mockReturnValue({
        refreshAll: vi.fn(),
        refreshHosts: vi.fn(),
        isPending: true,
        isError: false,
        variables: ['n2'],
      });
      const { unmount } = renderPage(fleet3());
      const scanAll = (name: string) =>
        screen.getByRole('button', { name }).parentElement as HTMLElement;

      fireEvent.mouseOver(scanAll('Scan all'));
      expect(await screen.findByRole('tooltip')).toHaveTextContent(
        'A scan request is being sent.'
      );
      unmount();

      useRefreshInventory.mockReturnValue({
        refreshAll: vi.fn(),
        refreshHosts: vi.fn(),
        isPending: false,
        isError: false,
      });
      hold(['n1']);
      renderPage(fleet3());

      fireEvent.mouseOver(scanAll('Scanning…'));
      expect(await screen.findByRole('tooltip')).toHaveTextContent(
        'A scan is already running.'
      );
    });
  });

  it('puts the local collection time and zone on the Collected hover', async () => {
    const collected = new Date(Date.now() - 3 * 60 * 1000).toISOString();
    renderPage([
      host({
        freshness: { consecutive_failures: 0, last_success_at: collected },
      }),
    ]);

    fireEvent.mouseOver(within(rowFor('node00')).getByText('3m ago'));
    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      `Last collected ${new Date(collected).toLocaleString()} (${browserTimezone()})`
    );
  });

  it("puts the local collection time and zone on a failing node's last collection", async () => {
    const collected = new Date(Date.now() - 40 * 60 * 1000).toISOString();
    renderPage([
      host({
        freshness: {
          consecutive_failures: 4,
          last_success_at: collected,
          failing_since: new Date(Date.now() - 25 * 60 * 1000).toISOString(),
          last_error: 'ssh: connection refused.',
        },
      }),
    ]);

    expect(rowFor('node00')).toHaveTextContent(
      'Last collected 40m ago. Expand for the full error.'
    );
    fireEvent.mouseOver(within(rowFor('node00')).getByText('40m ago'));
    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      `Last collected ${new Date(collected).toLocaleString()} (${browserTimezone()})`
    );
  });

  it('sends an empty page to the scans, not to PMM, since its rows are scan results', () => {
    renderPage([]);

    const empty = screen.getByTestId('om-empty-state');
    expect(empty).toHaveTextContent('There are no scan results yet');
    expect(empty).not.toHaveTextContent('PMM has no nodes registered');
    expect(
      within(empty).getByRole('link', { name: 'Go to Scans' })
    ).toHaveAttribute(
      'href',
      expect.stringMatching(/\/automations\?tab=scans$/)
    );
  });

  describe('a node whose scans are failing', () => {
    const TRACEBACK =
      'scan failed: Step \'run-script\' failed (exit code 1).\nTraceback (most recent call last):\n  File "probe.py", line 3\nSyntaxError: invalid syntax';
    const twoHoursAgo = () =>
      new Date(Date.now() - 2 * 3600 * 1000).toISOString();

    // The shape PMM Extensions answers with for a node that has never had a good scan:
    // no success time at all, which is exactly what used to hide its error.
    const failingHost = (
      freshness: Partial<OmInventoryHost['freshness']> = {}
    ) =>
      host({
        automation_eligible: false,
        automation_blocked_reasons: [
          "no scan has reported this node's operating system yet",
        ],
        freshness: {
          last_success_at: null,
          failing_since: twoHoursAgo(),
          consecutive_failures: 4,
          last_error: TRACEBACK,
          last_error_code: 'scan_crashed',
          last_run_id: 'run-42',
          ...freshness,
        },
      });

    const expand = (name: string) =>
      fireEvent.click(
        within(rowFor(name)).getByRole('button', { name: /expand/i })
      );

    it('states the failure on the row even though it never succeeded', () => {
      renderPage([failingHost()]);

      const row = rowFor('node00');
      // `failing_since` is two hours before the fixture was built, and a slow run can
      // render a second or more later - so "2h" may read "2h 1s". Exact text here
      // made the test pass or fail with the machine's load.
      expect(row).toHaveTextContent(
        /Failing for 2h( \d+s)?, 4 failed scans in a row: Scan crashed/
      );
      expect(row).toHaveTextContent('Never collected.');
    });

    // The install gate's sentence is a symptom of the failing scan, not its cause.
    it('says why it needs attention without hovering, naming the scan failure', () => {
      renderPage([failingHost()]);

      const row = rowFor('node00');
      expect(within(row).getByText('Needs attention')).toBeInTheDocument();
      expect(row).toHaveTextContent('Scans failing: Scan crashed');
      expect(row).not.toHaveTextContent('no scan has reported');
    });

    it('shows the whole error, its kind, the hint and the run in the expanded row', () => {
      renderPage([failingHost()]);
      expand('node00');

      const panel = within(screen.getByTestId('scan-failure'));
      // Whole and with its line breaks: a traceback folded onto one line is unreadable.
      expect(panel.getByTestId('scan-error').textContent).toBe(TRACEBACK);
      expect(
        panel.getByText('Scans failing: Scan crashed')
      ).toBeInTheDocument();
      expect(
        panel.getByText(/The scan crashed on the node\./)
      ).toBeInTheDocument();
      expect(panel.getByText(/4 failed scans in a row\./)).toBeInTheDocument();
      expect(
        panel.getByRole('link', { name: 'Open the scan that failed' })
      ).toHaveAttribute('href', '/automations?tab=scans&expand=run-42');
    });

    it('draws no run link when the server names no run', () => {
      renderPage([failingHost({ last_run_id: undefined })]);
      expand('node00');

      expect(screen.getByTestId('scan-error')).toBeInTheDocument();
      expect(
        screen.queryByRole('link', { name: 'Open the scan that failed' })
      ).toBeNull();
    });

    // Unrecognised and absent fold together: the raw error is the only honest answer.
    it.each([
      ['an unrecognised code', 'something_new'],
      ['no code at all', undefined],
    ])('shows the raw error and no hint for %s', (_label, code) => {
      renderPage([
        failingHost({
          last_error_code: code,
          last_error: 'probe exploded\nsecond line',
        }),
      ]);

      expect(rowFor('node00')).toHaveTextContent(
        /Failing for 2h( \d+s)?, 4 failed scans in a row: probe exploded/
      );
      expand('node00');
      expect(screen.getByTestId('scan-error').textContent).toBe(
        'probe exploded\nsecond line'
      );
      expect(
        within(screen.getByTestId('scan-failure')).getByText(
          'Scans failing: Scan failed'
        )
      ).toBeInTheDocument();
      // No sentence from the hint table for any kind.
      expect(
        screen.queryByText(
          /Check that|retried on the next scan|Install python3/
        )
      ).toBeNull();
    });

    it('shows none of it for a healthy node', () => {
      renderPage([host()]);
      const row = rowFor('node00');
      expect(row).not.toHaveTextContent('Failing');
      expect(row).not.toHaveTextContent('Needs attention');

      expand('node00');
      expect(screen.queryByTestId('scan-error')).toBeNull();
      expect(screen.queryByText(/Scans failing/)).toBeNull();
      expect(
        screen.queryByRole('link', { name: 'Open the scan that failed' })
      ).toBeNull();
    });
  });

  // Pedro, 2026-10-06: a failed scan of the PMM Server's own node is not a fleet
  // problem, so it is not counted - but it is still not hidden.
  describe("the PMM Server's own node", () => {
    const RED = 'rgb(211, 47, 47)';
    const failing = () => ({
      consecutive_failures: 3,
      failing_since: new Date().toISOString(),
      last_error: 'boom',
    });
    const nodes = () => [
      host({
        node_id: 'pmm',
        name: 'pmm-server',
        is_pmm_server_node: true,
        automation_eligible: false,
        automation_blocked_by_design: true,
        automation_blocked_reasons: [
          'this is the node PMM Server itself runs on, which Operations never installs onto',
        ],
        freshness: failing(),
      }),
      host({ node_id: 'node-2', name: 'node01', freshness: failing() }),
    ];

    it('says PMM Server on its Automation chip, with the reason on hover', async () => {
      renderPage([
        host({
          name: 'pmm-server',
          is_pmm_server_node: true,
          automation_eligible: false,
          automation_blocked_by_design: true,
          automation_blocked_reasons: [
            'this is the node PMM Server itself runs on, which Operations never installs onto',
          ],
        }),
      ]);

      const chip = within(rowFor('pmm-server')).getByText('PMM Server');
      expect(
        within(rowFor('pmm-server')).queryByText('Not a target')
      ).toBeNull();

      fireEvent.mouseOver(chip);
      expect((await screen.findByRole('tooltip')).textContent).toBe(
        'This is the node PMM Server itself runs on, which Operations never installs onto.'
      );
    });

    it('cannot be selected, and says why on hover and to a screen reader', async () => {
      renderPage(nodes());

      const checkbox = within(rowFor('pmm-server')).getByRole('checkbox', {
        name: 'Toggle select row',
      });
      expect(checkbox).toBeDisabled();
      // The same text as its Automation hover.
      const why =
        'This is the node PMM Server itself runs on, which Operations never installs onto.';
      expect(checkbox).toHaveAccessibleDescription(why);

      fireEvent.mouseOver(checkbox.closest('span.MuiBox-root') as HTMLElement);
      expect((await screen.findByRole('tooltip')).textContent).toBe(why);
    });

    it('keeps a node Operations cannot install onto selectable, with its reasons as sentences', async () => {
      renderPage([
        host({
          name: 'old-os',
          automation_eligible: false,
          automation_blocked_reasons: [
            'this node runs Ubuntu 20.04, which Operations cannot install onto (supported: Ubuntu 22.04, Ubuntu 24.04)',
            'PMM has no address for this node',
          ],
        }),
      ]);

      expect(within(rowFor('old-os')).getByRole('checkbox')).toBeEnabled();
      fireEvent.mouseOver(
        within(rowFor('old-os')).getByRole('button', {
          name: 'Install MongoDB',
        }).parentElement as HTMLElement
      );
      expect((await screen.findByRole('tooltip')).textContent).toBe(
        'This node runs Ubuntu 20.04, which Operations cannot install onto (supported: Ubuntu 22.04, Ubuntu 24.04). PMM has no address for this node.'
      );
    });

    it('is skipped by Select all', () => {
      renderPage(nodes());

      fireEvent.click(
        screen.getByRole('checkbox', { name: 'Toggle select all' })
      );

      expect(within(rowFor('node01')).getByRole('checkbox')).toBeChecked();
      expect(
        within(rowFor('pmm-server')).getByRole('checkbox')
      ).not.toBeChecked();
      expect(screen.getByText('selected')).toHaveTextContent('1 selected');
    });

    it('is left out of the failing count and its filter', () => {
      renderPage(nodes());

      fireEvent.click(screen.getByText('1 failing'));

      expect(rowFor('node01')).toBeTruthy();
      expect(screen.queryByText('pmm-server')).toBeNull();
    });

    it('still states its failure, without the alarm colour', () => {
      renderPage(nodes());

      const statement = (name: string) =>
        within(rowFor(name)).getByText(/^Failing for/);
      expect(getComputedStyle(statement('node01')).color).toBe(RED);
      expect(getComputedStyle(statement('pmm-server')).color).not.toBe(RED);

      fireEvent.click(
        within(rowFor('pmm-server')).getByRole('button', { name: /expand/i })
      );
      expect(
        getComputedStyle(
          within(screen.getByTestId('scan-failure')).getByText(/^Scans failing/)
        ).color
      ).not.toBe(RED);
    });
  });

  describe('feedback on the page itself', () => {
    const conflict = new OmApiError(
      409,
      'A scan is already running on node00. The nodes update when it finishes.'
    );

    it('says a scan is already running, and links to that scan', () => {
      useRefreshInventory.mockReturnValue({
        refreshAll: vi.fn(),
        refreshHosts: vi.fn(),
        isPending: false,
        isError: true,
        error: conflict,
        submittedAt: 10,
        reset: vi.fn(),
      });
      useActiveInventoryRun.mockReturnValue({
        run: { run_id: 'run-7', status: 'RUN_STATUS_RUNNING' },
        updatedAt: 20,
      });

      renderPage();

      expect(screen.getByText(conflict.message)).toBeInTheDocument();
      expect(
        screen.getByRole('link', { name: 'Open the running scan' })
      ).toHaveAttribute('href', expect.stringContaining('expand=run-7'));
    });

    it('takes the notice down once that scan is over', () => {
      const reset = vi.fn();
      useRefreshInventory.mockReturnValue({
        refreshAll: vi.fn(),
        refreshHosts: vi.fn(),
        isPending: false,
        isError: true,
        error: conflict,
        submittedAt: 10,
        reset,
      });
      useActiveInventoryRun.mockReturnValue({ run: undefined, updatedAt: 20 });

      renderPage();

      expect(reset).toHaveBeenCalled();
    });

    it('says a scan could not start when the request failed outright', () => {
      useRefreshInventory.mockReturnValue({
        refreshAll: vi.fn(),
        refreshHosts: vi.fn(),
        isPending: false,
        isError: true,
        error: new OmApiError(502, 'PMM Extensions did not answer'),
        submittedAt: 10,
        reset: vi.fn(),
      });

      renderPage();

      const error = screen.getByTestId('om-error');
      expect(error).toHaveTextContent('Could not start a scan');
      expect(error).toHaveTextContent('PMM Extensions did not answer');
    });

    it('filters to the failing nodes from their count, and back', () => {
      renderPage([
        host(),
        host({
          node_id: 'node-2',
          name: 'node01',
          freshness: {
            consecutive_failures: 2,
            failing_since: new Date().toISOString(),
            last_error: 'boom',
          },
        }),
      ]);

      fireEvent.click(screen.getByText('1 failing'));
      expect(rowFor('node01')).toBeTruthy();
      expect(screen.queryByText('node00')).toBeNull();

      fireEvent.click(screen.getByText('1 failing'));
      expect(rowFor('node00')).toBeTruthy();
    });

    it('says it reports readiness, not database health, and where health is', () => {
      renderPage();

      expect(
        screen.getByText(/not how its databases are doing/)
      ).toBeInTheDocument();
      expect(
        screen.getByRole('link', { name: 'Clusters' })
      ).toBeInTheDocument();
    });

    it('makes Scan all the heavier action', () => {
      renderPage();

      expect(screen.getByRole('button', { name: 'Scan all' })).toHaveClass(
        'MuiButton-contained'
      );
    });
  });

  describe('the filter in the URL', () => {
    const fleet = () => [
      host({ node_id: 'n1', name: 'empty-node' }),
      host({
        node_id: 'n2',
        name: 'monitored-node',
        services: [{ service_id: 's1' } as OmInventoryHost['services'][number]],
      }),
    ];

    it('opens on the filter named in ?filter=', () => {
      renderPage(fleet(), '/?filter=unmonitored');

      expect(rowFor('empty-node')).toBeTruthy();
      expect(screen.queryByText('monitored-node')).toBeNull();
      expect(screen.getByRole('button', { name: 'Not monitored' })).toHaveClass(
        'MuiChip-filled'
      );
    });

    // Not monitored also lists nodes an install cannot target, such as an unreachable one.
    it('shows only the nodes an install can target under Ready to install', () => {
      useOmBootstrapRuns.mockReturnValue({
        data: [{ status: 'running', hosts: [{ host: 'exec-4' }] }],
      });
      renderPage(
        [
          ...fleet(),
          host({
            node_id: 'n3',
            name: 'unreachable-node',
            automation_eligible: false,
            automation_blocked_reasons: [
              'this node has no automation agent that answers',
            ],
          }),
          host({
            node_id: 'n4',
            name: 'installing-node',
            executor_host: 'exec-4',
          }),
        ],
        '/?filter=ready'
      );

      expect(rowFor('empty-node')).toBeTruthy();
      expect(screen.queryByText('unreachable-node')).toBeNull();
      expect(screen.queryByText('installing-node')).toBeNull();
      expect(
        screen.getByRole('button', { name: 'Ready to install' })
      ).toHaveClass('MuiChip-filled');
    });

    it.each(['/', '/?filter=bogus'])('shows every node at %s', (route) => {
      renderPage(fleet(), route);

      expect(rowFor('empty-node')).toBeTruthy();
      expect(rowFor('monitored-node')).toBeTruthy();
      expect(screen.getByRole('button', { name: 'All' })).toHaveClass(
        'MuiChip-filled'
      );
    });

    it('writes a chip into the URL, keeps ?node=, and drops it again for All', () => {
      renderPage(fleet(), '/?node=empty-node');

      fireEvent.click(screen.getByRole('button', { name: 'Monitored' }));
      expect(currentLocation()).toBe('/?node=empty-node&filter=monitored');

      fireEvent.click(screen.getByRole('button', { name: 'All' }));
      expect(currentLocation()).toBe('/?node=empty-node');
    });
  });

  describe('Install MongoDB in the header', () => {
    const nodes = (count: number) =>
      Array.from({ length: count }, (_, index) =>
        host({ node_id: `n${index + 1}`, name: `node0${index}` })
      );
    const names = (count: number) => nodes(count).map((node) => node.name);

    const hoverBulkInstall = async () => {
      fireEvent.mouseOver(bulkInstall().parentElement as HTMLElement);
      return (await screen.findByRole('tooltip')).textContent;
    };

    it('is there with nothing selected, as the primary action, and says where to select', async () => {
      renderPage(nodes(3));

      expect(bulkInstall()).toHaveClass('MuiButton-contained');
      expect(bulkInstall()).toBeDisabled();
      expect(await hoverBulkInstall()).toMatch(
        /Select one node .* or three .* in the table below/
      );
    });

    it.each([2, 4])('stays disabled with %i nodes selected', (count) => {
      renderPage(nodes(count));

      selectRows(...names(count));

      expect(bulkInstall()).toBeDisabled();
    });

    it.each([
      [1, '/nodes/install?nodes=n1'],
      [3, '/nodes/install?nodes=n1,n2,n3'],
    ])('opens the wizard on %i selected nodes', (count, wizard) => {
      renderPage(nodes(count));

      selectRows(...names(count));
      expect(bulkInstall()).toBeEnabled();
      fireEvent.click(bulkInstall());

      expect(currentLocation()).toBe(wizard);
    });

    it('says why when a selected node is not eligible', async () => {
      renderPage([
        host({ node_id: 'n1', name: 'node00', automation_eligible: false }),
      ]);

      selectRows('node00');

      expect(bulkInstall()).toBeDisabled();
      expect(await hoverBulkInstall()).toBe(
        'Every selected node must be eligible for automation.'
      );
    });

    it('is the only bulk Install: the selection bar has none', () => {
      renderPage(nodes(3));

      selectRows(...names(3));

      expect(
        screen.getByRole('button', { name: 'Scan selected' })
      ).toBeInTheDocument();
      expect(
        screen
          .getAllByRole('button', { name: 'Install MongoDB' })
          .filter((button) => !button.closest('tr'))
      ).toHaveLength(1);
    });

    it('makes the row Install heavier than the row Scan', () => {
      renderPage();

      const row = rowFor('node00');
      expect(within(row).getByRole('button', { name: 'Scan' })).toHaveClass(
        'MuiButton-text'
      );
      expect(
        within(row).getByRole('button', { name: 'Install MongoDB' })
      ).toHaveClass('MuiButton-outlined');
    });
  });

  it('drops the bulk actions when the admin role goes away mid-selection', () => {
    const { rerender } = renderPage();
    fireEvent.click(
      within(rowFor('node00')).getByRole('checkbox', { name: /select row/i })
    );
    expect(
      screen.getByRole('button', { name: 'Scan selected' })
    ).toBeInTheDocument();

    asReadOnlyReader();
    rerender(
      <SnackbarProvider>
        <MemoryRouter initialEntries={['/']}>
          <NodesPage />
          <LocationProbe />
        </MemoryRouter>
      </SnackbarProvider>
    );

    expect(screen.queryByRole('button', { name: 'Scan selected' })).toBeNull();
    expect(
      screen.queryByRole('button', { name: 'Remove duplicate entries' })
    ).toBeNull();
  });

  describe('for a reader who may look but not act', () => {
    beforeEach(() => {
      asReadOnlyReader();
    });

    it('disables every action, and says why to pointer and keyboard alike', async () => {
      renderPage();

      const row = rowFor('node00');
      const scan = within(row).getByRole('button', { name: 'Scan' });
      for (const button of [
        scan,
        screen.getByRole('button', { name: 'Scan all' }),
        ...screen.getAllByRole('button', { name: 'Install MongoDB' }),
      ]) {
        expect(button).toBeDisabled();
        expect(button).toHaveAccessibleDescription(ADMIN_REQUIRED);
      }
      const wrapper = scan.parentElement as HTMLElement;
      expect(wrapper).toHaveAttribute('tabindex', '0');
      fireEvent.mouseOver(wrapper);
      expect(await screen.findByRole('tooltip')).toHaveTextContent(
        ADMIN_REQUIRED
      );
    });

    it('offers no selection and no row menu', () => {
      renderPage();

      const row = rowFor('node00');
      expect(within(row).queryByRole('checkbox')).toBeNull();
      expect(
        within(row).queryByRole('button', { name: /More actions/ })
      ).toBeNull();
    });

    it('does not tell the reader to press a button they cannot', () => {
      renderPage([]);

      expect(
        screen.getByText(/There are no scan results yet\.$/)
      ).toBeInTheDocument();
      expect(screen.queryByText(/press Scan all/)).toBeNull();
    });
  });
});
