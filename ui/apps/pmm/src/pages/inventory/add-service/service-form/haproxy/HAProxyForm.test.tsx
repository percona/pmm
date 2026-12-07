import { screen } from '@testing-library/react';
import { addService } from 'api/services';
import { MetricsMode } from 'types/services.types';
import { InventoryNodeType } from 'types/nodes.types';
import {
  mockAddService,
  mockNodes,
  pickNode,
  renderServiceForm,
  sentPayload,
  submit,
  type,
} from '../ServiceForm.testUtils';
import { HAProxyForm } from './HAProxyForm';

vi.mock('api/services', () => ({ addService: vi.fn() }));
vi.mock('api/nodes', () => ({ listNodes: vi.fn() }));
vi.mock('notistack', () => ({ enqueueSnackbar: vi.fn() }));

describe('HAProxyForm', () => {
  beforeEach(() => {
    mockAddService();
    mockNodes();
  });

  it('adds an HAProxy exporter scraped from a remote node', async () => {
    renderServiceForm(HAProxyForm);

    type('text-input-address', ' haproxy.example.com ');
    type('text-input-username', ' stats ');
    type('text-input-password', ' secret ');
    submit();

    expect(await sentPayload('haproxy')).toEqual({
      serviceName: 'haproxy.example.com',
      address: 'haproxy.example.com',
      environment: '',
      cluster: '',
      replicationSet: '',
      customLabels: undefined,
      addNode: {
        nodeName: 'haproxy.example.com',
        nodeType: InventoryNodeType.remote,
      },
      metricsMode: MetricsMode.pull,
      skipConnectionCheck: false,
      tlsSkipVerify: false,
      listenPort: 8404,
      username: 'stats',
      password: ' secret ',
    });
  });

  it('does not preselect a node', async () => {
    renderServiceForm(HAProxyForm);

    expect(await screen.findByTestId('select-input-node-id')).toHaveValue('');
  });

  it('adds an HAProxy exporter running on a picked client node', async () => {
    renderServiceForm(HAProxyForm);

    type('text-input-address', 'haproxy.example.com');
    await pickNode('client');
    expect(screen.queryByTestId('text-input-address')).not.toBeInTheDocument();
    type('text-input-service-name', 'haproxy');
    submit();

    const haproxy = await sentPayload('haproxy');
    expect(haproxy).toEqual(
      expect.objectContaining({
        serviceName: 'haproxy',
        nodeId: 'client',
        listenPort: 8404,
      })
    );
    expect(haproxy).not.toHaveProperty('address');
    expect(haproxy).not.toHaveProperty('addNode');
    expect(haproxy).not.toHaveProperty('metricsMode');
  });

  it('requires a service name on a picked node', async () => {
    renderServiceForm(HAProxyForm);

    await pickNode('client');
    submit();

    expect(await screen.findByText('Required field')).toBeInTheDocument();
    expect(addService).not.toHaveBeenCalled();
  });

  it('adds a remote node again once the picked node is cleared', async () => {
    renderServiceForm(HAProxyForm);

    await pickNode('client');
    await pickNode('None');
    type('text-input-address', 'haproxy.example.com');
    submit();

    const haproxy = await sentPayload('haproxy');
    expect(haproxy).toEqual(
      expect.objectContaining({
        address: 'haproxy.example.com',
        addNode: {
          nodeName: 'haproxy.example.com',
          nodeType: InventoryNodeType.remote,
        },
        metricsMode: MetricsMode.pull,
      })
    );
    expect(haproxy).not.toHaveProperty('nodeId');
  });

  it('does not offer skipping TLS verification', () => {
    renderServiceForm(HAProxyForm);

    expect(
      screen.queryByTestId('switch-input-tls-skip-verify')
    ).not.toBeInTheDocument();
  });
});
