import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { FC } from 'react';
import { FormProvider, useForm, useWatch } from 'react-hook-form';
import { useNodes } from 'hooks/api/useNodes';
import { AgentStatus, AgentType } from 'types/agent.types';
import { NodeType, type ManagedNode } from 'types/nodes.types';
import { ServiceStatus } from 'types/services.types';
import { TestWrapper } from 'utils/testWrapper';
import { NodesAgents } from './NodesAgents';
import { Messages } from './NodesAgents.messages';

vi.mock('hooks/api/useNodes', () => ({ useNodes: vi.fn() }));

const pmmAgent = (agentId: string) => ({
  agentId,
  agentType: AgentType.pmmAgent,
  status: AgentStatus.running,
  isConnected: true,
  disabled: false,
  properties: {},
});

const NODE: Omit<ManagedNode, 'nodeId' | 'nodeName' | 'agents'> = {
  nodeType: NodeType.generic,
  address: '',
  isPmmServerNode: false,
  isPmmInternalNode: false,
  isPmmProtectedNode: false,
  status: ServiceStatus.up,
  customLabels: {},
  services: [],
  properties: {},
};

const mockNodes = (nodes: ManagedNode[]) =>
  vi.mocked(useNodes).mockReturnValue({
    data: nodes,
    isLoading: false,
  } as ReturnType<typeof useNodes>);

const Values: FC = () => {
  const [nodeId, pmmAgentId, address] = useWatch({
    name: ['nodeId', 'pmmAgentId', 'address'],
  });
  return (
    <output data-testid="values">{`${nodeId}|${pmmAgentId}|${address}`}</output>
  );
};

const Form: FC<{ optional?: boolean }> = ({ optional }) => {
  const methods = useForm({
    defaultValues: { nodeId: '', pmmAgentId: '', address: '' },
  });
  return (
    <FormProvider {...methods}>
      <NodesAgents optional={optional} />
      <input data-testid="address" {...methods.register('address')} />
      <Values />
    </FormProvider>
  );
};

const renderPicker = (optional?: boolean) =>
  render(
    <TestWrapper>
      <Form optional={optional} />
    </TestWrapper>
  );

const pickNode = async (name: string) => {
  fireEvent.mouseDown(screen.getAllByRole('combobox')[0]);
  fireEvent.click(await screen.findByRole('option', { name }));
};

describe('NodesAgents', () => {
  it('preselects the PMM Server node and its only agent', async () => {
    mockNodes([
      {
        ...NODE,
        nodeId: 'client',
        nodeName: 'client',
        agents: [pmmAgent('client-agent')],
      },
      {
        ...NODE,
        nodeId: 'pmm-server',
        nodeName: 'pmm-server',
        isPmmServerNode: true,
        agents: [pmmAgent('pmm-server')],
      },
    ]);

    renderPicker();

    await waitFor(() =>
      expect(screen.getByTestId('values')).toHaveTextContent(
        'pmm-server|pmm-server|'
      )
    );
    expect(screen.getByTestId('select-node-id-button')).toHaveTextContent(
      'pmm-server'
    );
    expect(screen.getByTestId('select-input-pmm-agent-id')).toBeDisabled();
  });

  it('points the address at localhost on a client node', async () => {
    mockNodes([
      {
        ...NODE,
        nodeId: 'client',
        nodeName: 'client',
        agents: [pmmAgent('client-agent')],
      },
    ]);

    renderPicker();

    await waitFor(() =>
      expect(screen.getByTestId('values')).toHaveTextContent(
        'client|client-agent|localhost'
      )
    );
  });

  it('leaves the agent to the user when the node runs several', async () => {
    mockNodes([
      {
        ...NODE,
        nodeId: 'client',
        nodeName: 'client',
        agents: [pmmAgent('agent-1'), pmmAgent('agent-2')],
      },
    ]);

    renderPicker();

    await waitFor(() =>
      expect(screen.getByTestId('values')).toHaveTextContent('client||')
    );
    expect(screen.getByTestId('select-input-pmm-agent-id')).toBeEnabled();
  });

  it('switches to the agent of a node picked by the user', async () => {
    mockNodes([
      {
        ...NODE,
        nodeId: 'pmm-server',
        nodeName: 'pmm-server',
        isPmmServerNode: true,
        agents: [pmmAgent('pmm-server')],
      },
      {
        ...NODE,
        nodeId: 'client',
        nodeName: 'client',
        agents: [pmmAgent('client-agent')],
      },
    ]);

    renderPicker();

    await waitFor(() =>
      expect(screen.getByTestId('values')).toHaveTextContent(
        'pmm-server|pmm-server|'
      )
    );

    fireEvent.mouseDown(screen.getAllByRole('combobox')[0]);
    fireEvent.click(await screen.findByRole('option', { name: 'client' }));

    await waitFor(() =>
      expect(screen.getByTestId('values')).toHaveTextContent(
        'client|client-agent|localhost'
      )
    );
  });

  describe('optional', () => {
    const NODES: ManagedNode[] = [
      {
        ...NODE,
        nodeId: 'pmm-server',
        nodeName: 'pmm-server',
        isPmmServerNode: true,
        agents: [pmmAgent('pmm-server')],
      },
      {
        ...NODE,
        nodeId: 'client',
        nodeName: 'client',
        agents: [pmmAgent('client-agent')],
      },
    ];

    it('does not preselect a node', async () => {
      mockNodes(NODES);
      renderPicker(true);

      fireEvent.mouseDown(screen.getAllByRole('combobox')[0]);
      expect(
        await screen.findByRole('option', { name: 'pmm-server' })
      ).toBeInTheDocument();
      expect(screen.getByTestId('values')).toHaveTextContent(/^\|\|$/);
    });

    it('picks only a node, without an agent picker or an address', async () => {
      mockNodes(NODES);
      renderPicker(true);

      expect(screen.getAllByRole('combobox')).toHaveLength(1);
      await pickNode('client');
      await waitFor(() =>
        expect(screen.getByTestId('values')).toHaveTextContent(/^client\|\|$/)
      );
      expect(screen.getByText(Messages.scrapedOnNode)).toBeInTheDocument();
    });

    it('clears the node when None is picked', async () => {
      mockNodes(NODES);
      renderPicker(true);

      await pickNode('client');
      await pickNode('None');
      await waitFor(() =>
        expect(screen.getByTestId('values')).toHaveTextContent(/^\|\|$/)
      );
      expect(
        screen.queryByText(Messages.scrapedOnNode)
      ).not.toBeInTheDocument();
    });
  });

  describe('going back to the PMM Server node', () => {
    const NODES: ManagedNode[] = [
      {
        ...NODE,
        nodeId: 'pmm-server',
        nodeName: 'pmm-server',
        isPmmServerNode: true,
        agents: [pmmAgent('pmm-server')],
      },
      {
        ...NODE,
        nodeId: 'client',
        nodeName: 'client',
        agents: [pmmAgent('client-agent')],
      },
    ];

    it('clears the localhost it filled in', async () => {
      mockNodes(NODES);
      renderPicker();

      await pickNode('client');
      await waitFor(() =>
        expect(screen.getByTestId('values')).toHaveTextContent(
          'client|client-agent|localhost'
        )
      );

      await pickNode('pmm-server');
      await waitFor(() =>
        expect(screen.getByTestId('values')).toHaveTextContent(
          /^pmm-server\|pmm-server\|$/
        )
      );
    });

    it('keeps a localhost the user typed', async () => {
      mockNodes(NODES);
      renderPicker();

      fireEvent.change(screen.getByTestId('address'), {
        target: { value: 'localhost' },
      });
      await pickNode('client');
      await pickNode('pmm-server');

      await waitFor(() =>
        expect(screen.getByTestId('values')).toHaveTextContent(
          'pmm-server|pmm-server|localhost'
        )
      );
    });
  });
});
