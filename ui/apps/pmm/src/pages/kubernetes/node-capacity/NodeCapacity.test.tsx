import { fireEvent, render, screen } from '@testing-library/react';
import type { NodeCapacity as Node } from 'api/kubernetes';
import { TestWrapper } from 'utils/testWrapper';
import NodeCapacity from './NodeCapacity';

const mocks = vi.hoisted(() => ({
  useNodeCapacity: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock('hooks/api/useKubernetes', () => ({
  useNodeCapacity: mocks.useNodeCapacity,
}));

vi.mock('react-router-dom', async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useNavigate: () => mocks.navigate,
}));

const node = (over: Partial<Node>): Node => ({
  cluster: 'prod',
  node: 'n1',
  cpu: 0.5,
  memory: 0.5,
  disk: 0.3,
  pods: 10,
  failingPods: 0,
  ...over,
});

const NODES = [
  node({ cluster: 'prod', node: 'n1', cpu: 0.9, memory: 0.9 }),
  node({ cluster: 'prod', node: 'n2', failingPods: 2 }),
  node({ cluster: 'dev', node: 'n3', disk: 0.9 }),
];

const renderPage = () =>
  render(
    <TestWrapper>
      <NodeCapacity />
    </TestWrapper>
  );

describe('NodeCapacity', () => {
  beforeEach(() => {
    mocks.useNodeCapacity.mockReset();
    mocks.navigate.mockReset();
  });

  it('draws one dot per node and summarizes them', () => {
    mocks.useNodeCapacity.mockReturnValue({ data: NODES });
    renderPage();

    expect(screen.getAllByTestId('node-dot')).toHaveLength(3);
    expect(
      screen.getByText(
        '3 nodes shown: 1 above 80% CPU and memory, 1 with failing pods, 1 with a root disk above 85%.'
      )
    ).toBeInTheDocument();
  });

  it('hides a cluster when its chip is clicked', () => {
    mocks.useNodeCapacity.mockReturnValue({ data: NODES });
    renderPage();

    fireEvent.click(screen.getByText('dev'));

    expect(screen.getAllByTestId('node-dot')).toHaveLength(2);
  });

  it('keeps only nodes with failing pods when the switch is on', () => {
    mocks.useNodeCapacity.mockReturnValue({ data: NODES });
    renderPage();

    fireEvent.click(screen.getByLabelText('Failing pods only'));

    expect(screen.getAllByTestId('node-dot')).toHaveLength(1);
  });

  it('says so when no node matches the filters', () => {
    mocks.useNodeCapacity.mockReturnValue({ data: [node({})] });
    renderPage();

    fireEvent.click(screen.getByLabelText('Failing pods only'));

    expect(
      screen.getByText(
        'No node matches: show more clusters, or turn off Failing pods only.'
      )
    ).toBeInTheDocument();
  });

  it('opens the node dashboard on click', () => {
    mocks.useNodeCapacity.mockReturnValue({
      data: [node({ cluster: 'prod', node: 'n1' })],
    });
    renderPage();

    fireEvent.click(screen.getByTestId('node-dot'));

    expect(mocks.navigate).toHaveBeenCalledWith(
      '/graph/d/k8s-node/kubernetes-node?var-k8s_cluster=prod&var-node=n1'
    );
  });

  it('shows an error when the nodes cannot be loaded', () => {
    mocks.useNodeCapacity.mockReturnValue({ isError: true });
    renderPage();

    expect(screen.getByText('Unable to load the nodes.')).toBeInTheDocument();
  });

  it('says when no node reports yet', () => {
    mocks.useNodeCapacity.mockReturnValue({ data: [] });
    renderPage();

    expect(
      screen.getByText('No Kubernetes node reports CPU and memory yet.')
    ).toBeInTheDocument();
  });
});
