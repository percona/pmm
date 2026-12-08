import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { listManagedServices, removeService } from 'api/services';
import { Route, Routes } from 'react-router-dom';
import { AgentStatus, AgentType } from 'types/agent.types';
import { ServiceStatus, type ManagedService } from 'types/services.types';
import { TEST_MANAGED_SERVICE } from 'utils/testStubs';
import {
  wrapWithQueryProvider,
  wrapWithSnackbarProvider,
} from 'utils/testUtils';
import { TestWrapper } from 'utils/testWrapper';
import { CLUSTERS_SWITCH_KEY } from '../Inventory.constants';
import { Services } from './Services';
import type { ServiceRow } from './Services.types';
import { Messages } from './Services.messages';

vi.mock('api/services');

const { exportServicesToCsv } = vi.hoisted(() => ({
  exportServicesToCsv: vi.fn<(services: ServiceRow[]) => void>(),
}));

vi.mock('./export/exportServicesToCsv', () => ({ exportServicesToCsv }));

const exportedServiceIds = () =>
  vi
    .mocked(exportServicesToCsv)
    .mock.calls[0][0].map(({ serviceId }) => serviceId);

const service = (
  serviceId: string,
  serviceName: string,
  cluster: string
): ManagedService => ({
  ...TEST_MANAGED_SERVICE,
  serviceId,
  serviceName,
  cluster,
  nodeId: 'node-1',
  nodeName: 'node-1',
  status: ServiceStatus.up,
  agents: [
    {
      agentId: `${serviceId}-exporter`,
      agentType: AgentType.mysqldExporter,
      status: AgentStatus.running,
      isConnected: false,
      disabled: false,
      properties: {},
    },
  ],
  labels: { environment: 'prod' },
});

const SERVICES = [
  service('service-1', 'mysql-1', 'cluster-1'),
  service('service-2', 'mysql-2', 'cluster-1'),
  service('service-3', 'pg-1', ''),
];

const renderServices = (path = '/inventory/services') =>
  render(
    <TestWrapper routerProps={{ initialEntries: [path] }}>
      {wrapWithQueryProvider(
        wrapWithSnackbarProvider(
          <Routes>
            <Route path="/inventory/services" element={<Services />} />
          </Routes>
        )
      )}
    </TestWrapper>
  );

const search = (text: string) => {
  fireEvent.click(screen.getByRole('button', { name: 'Show/Hide search' }));
  fireEvent.change(screen.getByPlaceholderText('Search'), {
    target: { value: text },
  });
};

const confirmDeletion = async () => {
  const modal = await screen.findByTestId('inventory-delete-modal');
  fireEvent.click(within(modal).getByTestId('inventory-delete-modal-confirm'));
};

describe('Services', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    vi.mocked(listManagedServices).mockResolvedValue({ services: SERVICES });
    vi.mocked(removeService).mockResolvedValue();
  });

  it('lists the services, linking to their node', async () => {
    renderServices();

    expect(await screen.findByText('mysql-1')).toBeInTheDocument();
    expect(screen.getByText('pg-1')).toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: 'node-1' })[0]).toHaveAttribute(
      'href',
      '/inventory/nodes?nodes.f.nodeId=node-1'
    );
    expect(screen.getByTestId('add-service-button')).toHaveAttribute(
      'href',
      '/graph/add-instance'
    );
  });

  it('explains the address column in its header', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    const header = screen.getByRole('columnheader', { name: /Address/ });
    fireEvent.mouseOver(within(header).getByTestId('address-info-icon'));

    expect(await screen.findByRole('tooltip')).toHaveTextContent(
      Messages.addressInfo
    );
  });

  it('does not sort the address column when its info icon is clicked', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    const header = screen.getByRole('columnheader', { name: /Address/ });
    fireEvent.click(within(header).getByTestId('address-info-icon'));

    expect(header).toHaveAttribute('aria-sort', 'none');
  });

  it('opens the status legend from the keyboard, without sorting on click', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    const icon = screen.getByTestId('status-info-icon');
    fireEvent.keyDown(document.body, { key: 'Tab' });
    act(() => icon.focus());

    expect(icon).toHaveFocus();
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Up');

    fireEvent.click(icon);

    expect(
      screen.getByRole('columnheader', { name: /Status/ })
    ).toHaveAttribute('aria-sort', 'none');
  });

  it('deletes a service from its actions, in force mode', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    fireEvent.click(screen.getAllByRole('button', { name: 'Row Actions' })[0]);
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }));

    const modal = await screen.findByTestId('inventory-delete-modal');
    expect(
      within(modal).getByTestId('inventory-delete-modal-message')
    ).toHaveTextContent('By deleting service “mysql-1”');
    fireEvent.click(within(modal).getByRole('checkbox'));
    await confirmDeletion();

    await waitFor(() =>
      expect(removeService).toHaveBeenCalledWith({
        serviceId: 'service-1',
        force: true,
      })
    );
  });

  it('deletes the selected services', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    expect(screen.getByTestId('delete-services-button')).toBeDisabled();

    const [firstRow, secondRow] = screen.getAllByRole('checkbox', {
      name: 'Toggle select row',
    });
    fireEvent.click(firstRow);
    fireEvent.click(secondRow);
    fireEvent.click(screen.getByTestId('delete-services-button'));

    expect(
      await screen.findByTestId('inventory-delete-modal-message')
    ).toHaveTextContent('permanently delete 2 services');
    await confirmDeletion();

    await waitFor(() => expect(removeService).toHaveBeenCalledTimes(2));
    expect(removeService).toHaveBeenCalledWith({
      serviceId: 'service-1',
      force: false,
    });
    expect(removeService).toHaveBeenCalledWith({
      serviceId: 'service-2',
      force: false,
    });
  });

  it('keeps the delete dialog and selection until its delete settles', async () => {
    let finishDelete: () => void = () => {};
    vi.mocked(removeService).mockReturnValue(
      new Promise<void>((resolve) => {
        finishDelete = resolve;
      })
    );
    renderServices();

    await screen.findByText('mysql-1');
    fireEvent.click(
      screen.getAllByRole('checkbox', { name: 'Toggle select row' })[0]
    );
    fireEvent.click(screen.getByTestId('delete-services-button'));
    await confirmDeletion();
    await waitFor(() => expect(removeService).toHaveBeenCalled());

    const modal = screen.getByTestId('inventory-delete-modal');
    expect(
      within(modal).getByTestId('inventory-delete-modal-cancel')
    ).toBeDisabled();
    fireEvent.keyDown(modal, { key: 'Escape' });
    expect(
      within(modal).getByTestId('inventory-delete-modal-message')
    ).toHaveTextContent('By deleting service “mysql-1”');
    expect(screen.getByTestId('delete-services-button')).toBeEnabled();

    await act(async () => finishDelete());

    await waitFor(() =>
      expect(
        screen.queryByTestId('inventory-delete-modal')
      ).not.toBeInTheDocument()
    );
    expect(screen.getByTestId('delete-services-button')).toBeDisabled();
  });

  it('organizes the services by clusters', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    fireEvent.click(
      screen.getByRole('switch', { name: 'Organize by Clusters' })
    );

    expect(await screen.findByText('cluster-1')).toBeInTheDocument();
    expect(screen.getByText('Non-clustered services')).toBeInTheDocument();
    expect(screen.queryByText('mysql-1')).not.toBeInTheDocument();
    expect(localStorage.getItem(CLUSTERS_SWITCH_KEY)).toBe('true');
  });

  it('filters on a Warning monitoring status', async () => {
    const warning = service('service-4', 'mysql-3', '');
    vi.mocked(listManagedServices).mockResolvedValue({
      services: [
        ...SERVICES,
        { ...warning, agents: [{ ...warning.agents[0], disabled: true }] },
      ],
    });
    renderServices('/inventory/services?services.f.agentsStatus=Warning');

    expect(await screen.findByText('mysql-3')).toBeInTheDocument();
    expect(screen.queryByText('mysql-1')).not.toBeInTheDocument();
    expect(
      within(
        screen.getByRole('columnheader', { name: /Monitoring/ })
      ).getByText('Warning')
    ).toBeInTheDocument();
  });

  it('filters on the service from the URL, showing its ID column', async () => {
    renderServices('/inventory/services?services.f.serviceId=service-2');

    expect(await screen.findByText('mysql-2')).toBeInTheDocument();
    expect(screen.queryByText('mysql-1')).not.toBeInTheDocument();
    expect(screen.queryByText('pg-1')).not.toBeInTheDocument();
    expect(
      screen.getByRole('columnheader', { name: /Service ID/ })
    ).toBeInTheDocument();
  });

  it('shows the service ID column from the columns menu', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    expect(
      screen.queryByRole('columnheader', { name: /Service ID/ })
    ).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Show/Hide columns' }));
    const menu = await screen.findByRole('menu');
    fireEvent.click(within(menu).getByText('Service ID'));
    fireEvent.keyDown(menu, { key: 'Escape' });

    expect(
      await screen.findByRole('columnheader', { name: /Service ID/ })
    ).toBeInTheDocument();
    expect(
      JSON.parse(localStorage.getItem('inventory-services.columns') ?? '{}')
    ).toMatchObject({ serviceId: true });
  });

  it('keeps the service ID column hidden after a change made while filtered', async () => {
    renderServices('/inventory/services?services.f.serviceId=service-2');

    await screen.findByText('mysql-2');
    fireEvent.click(screen.getByRole('button', { name: 'Show/Hide columns' }));
    const menu = await screen.findByRole('menu');
    fireEvent.click(within(menu).getByText('Port'));
    fireEvent.keyDown(menu, { key: 'Escape' });

    await waitFor(() =>
      expect(
        JSON.parse(localStorage.getItem('inventory-services.columns') ?? '{}')
      ).toMatchObject({ port: false, serviceId: false })
    );
  });

  it('exports the services matching the filters', async () => {
    renderServices('/inventory/services?services.f.serviceName=mysql');

    await screen.findByText('mysql-1');
    fireEvent.click(screen.getByTestId('export-services-button'));

    expect(exportedServiceIds()).toEqual(['service-1', 'service-2']);
  });

  it('exports the services of collapsed clusters too', async () => {
    localStorage.setItem(CLUSTERS_SWITCH_KEY, 'true');
    renderServices();

    await screen.findByText('cluster-1');
    expect(screen.queryByText('mysql-1')).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('export-services-button'));

    expect(exportedServiceIds()).toEqual([
      'service-3',
      'service-1',
      'service-2',
    ]);
  });

  it('exports only the selected services', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    const [firstRow, , thirdRow] = screen.getAllByRole('checkbox', {
      name: 'Toggle select row',
    });
    fireEvent.click(firstRow);
    fireEvent.click(thirdRow);
    fireEvent.click(screen.getByTestId('export-services-button'));

    expect(exportedServiceIds()).toEqual(['service-1', 'service-3']);
  });

  it('acts only on the selected services the filters leave visible', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    const [firstRow, , thirdRow] = screen.getAllByRole('checkbox', {
      name: 'Toggle select row',
    });
    fireEvent.click(firstRow);
    fireEvent.click(thirdRow);
    search('mysql');

    await waitFor(() =>
      expect(screen.queryByText('pg-1')).not.toBeInTheDocument()
    );
    expect(screen.getByText('1 selected')).toBeInTheDocument();
    fireEvent.click(screen.getByTestId('export-services-button'));
    expect(exportedServiceIds()).toEqual(['service-1']);

    fireEvent.click(screen.getByTestId('delete-services-button'));
    expect(
      await screen.findByTestId('inventory-delete-modal-message')
    ).toHaveTextContent('By deleting service “mysql-1”');
  });

  it('keeps a selection the filters hide, without acting on it', async () => {
    renderServices();

    await screen.findByText('mysql-1');
    const [firstRow, secondRow] = screen.getAllByRole('checkbox', {
      name: 'Toggle select row',
    });
    fireEvent.click(firstRow);
    fireEvent.click(secondRow);
    search('no-such-service');

    await waitFor(() =>
      expect(screen.queryByText('mysql-1')).not.toBeInTheDocument()
    );
    expect(screen.queryByText(/selected/)).not.toBeInTheDocument();
    expect(screen.getByTestId('delete-services-button')).toBeDisabled();
    expect(screen.getByTestId('export-services-button')).toBeDisabled();

    fireEvent.change(screen.getByPlaceholderText('Search'), {
      target: { value: '' },
    });

    expect(await screen.findByText('2 selected')).toBeInTheDocument();
  });

  it('searches and selects the services of the clusters', async () => {
    localStorage.setItem(CLUSTERS_SWITCH_KEY, 'true');
    renderServices('/inventory/services?services.q=mysql-2');

    expect(await screen.findByText('mysql-2')).toBeInTheDocument();
    expect(screen.queryByText('mysql-1')).not.toBeInTheDocument();
    expect(
      screen.queryByText('Non-clustered services')
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('export-services-button'));

    expect(exportedServiceIds()).toEqual(['service-2']);

    const serviceRow = screen
      .getAllByRole('row')
      .find((row) => within(row).queryByText('mysql-2'));
    fireEvent.click(
      within(serviceRow as HTMLElement).getByRole('checkbox', {
        name: 'Toggle select row',
      })
    );

    expect(screen.getByText('1 selected')).toBeInTheDocument();
  });

  it('exports the services of every page', async () => {
    const services = Array.from({ length: 30 }, (_, index) =>
      service(`service-${index + 10}`, `mysql-${index + 10}`, '')
    );
    vi.mocked(listManagedServices).mockResolvedValue({ services });
    renderServices();

    await screen.findByText('mysql-10');
    expect(screen.queryByText('mysql-39')).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('export-services-button'));

    expect(exportedServiceIds()).toHaveLength(30);
  });

  it('disables the export without services', async () => {
    vi.mocked(listManagedServices).mockResolvedValue({ services: [] });
    renderServices();

    expect(
      await screen.findByText('No services available')
    ).toBeInTheDocument();
    expect(screen.getByTestId('export-services-button')).toBeDisabled();
  });

  it('expands the clusters holding the filtered services', async () => {
    localStorage.setItem(CLUSTERS_SWITCH_KEY, 'true');
    renderServices('/inventory/services?services.f.serviceId=service-2');

    expect(await screen.findByText('mysql-2')).toBeInTheDocument();
    expect(screen.getByText('cluster-1')).toBeInTheDocument();
    expect(
      screen.queryByText('Non-clustered services')
    ).not.toBeInTheDocument();
  });
});
