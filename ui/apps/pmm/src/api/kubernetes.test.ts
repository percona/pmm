import {
  getNodeCapacity,
  hasKubernetesData,
  joinNodeCapacity,
  NODE_CAPACITY_QUERIES,
} from './kubernetes';

const { get } = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock('./api', () => ({ grafanaApi: { get } }));

describe('hasKubernetesData', () => {
  beforeEach(() => {
    get.mockReset();
  });

  it('sends the presence query', async () => {
    get.mockResolvedValue({ data: { data: { result: [] } } });

    await hasKubernetesData();

    expect(get).toHaveBeenCalledWith(
      '/datasources/proxy/uid/PA58DA793C7250F1B/api/v1/query',
      { params: { query: 'group(kube_node_info{k8s_cluster_id!=""})' } }
    );
  });

  it('is true when a labelled cluster exists', async () => {
    get.mockResolvedValue({
      data: { data: { result: [{ metric: {}, value: [0, '1'] }] } },
    });

    expect(await hasKubernetesData()).toBe(true);
  });

  it('is false when there is no Kubernetes data', async () => {
    get.mockResolvedValue({ data: { data: { result: [] } } });

    expect(await hasKubernetesData()).toBe(false);
  });

  it('rejects when the request fails', async () => {
    get.mockRejectedValue(new Error('502'));

    await expect(hasKubernetesData()).rejects.toThrow('502');
  });
});

const sample = (cluster: string, node: string, v: string) => ({
  metric: { k8s_cluster_id: cluster, node },
  value: [0, v] as [number, string],
});
const none = { cpu: [], memory: [], disk: [], pods: [], failingPods: [] };

describe('joinNodeCapacity', () => {
  it('joins every metric of a node into one row', () => {
    expect(
      joinNodeCapacity({
        cpu: [sample('a', 'n1', '0.5')],
        memory: [sample('a', 'n1', '0.25')],
        disk: [sample('a', 'n1', '0.9')],
        pods: [sample('a', 'n1', '12')],
        failingPods: [sample('a', 'n1', '2')],
      })
    ).toEqual([
      {
        cluster: 'a',
        node: 'n1',
        cpu: 0.5,
        memory: 0.25,
        disk: 0.9,
        pods: 12,
        failingPods: 2,
      },
    ]);
  });

  it('keeps nodes of the same name in different clusters apart', () => {
    const rows = joinNodeCapacity({
      ...none,
      cpu: [sample('b', 'node-1', '0.1'), sample('a', 'node-1', '0.2')],
      memory: [sample('b', 'node-1', '0.3'), sample('a', 'node-1', '0.4')],
    });

    expect(rows.map((r) => [r.cluster, r.cpu, r.memory])).toEqual([
      ['a', 0.2, 0.4],
      ['b', 0.1, 0.3],
    ]);
  });

  it('drops nodes without CPU or memory and zeroes missing counts', () => {
    const rows = joinNodeCapacity({
      ...none,
      cpu: [sample('a', 'n1', '0.1'), sample('a', 'n2', '0.2')],
      memory: [sample('a', 'n1', '0.3')],
      pods: [sample('a', 'n2', '4')],
    });

    expect(rows).toEqual([
      expect.objectContaining({ node: 'n1', pods: 0, failingPods: 0 }),
    ]);
  });

  it('ignores series without a cluster or node', () => {
    expect(
      joinNodeCapacity({
        ...none,
        cpu: [{ metric: { node: 'n1' }, value: [0, '0.1'] }],
        memory: [{ metric: { k8s_cluster_id: 'a' }, value: [0, '0.1'] }],
      })
    ).toEqual([]);
  });
});

describe('getNodeCapacity', () => {
  beforeEach(() => {
    get.mockReset();
  });

  it('sends one instant query per metric and joins the answers', async () => {
    get.mockImplementation((_url: string, { params }) => {
      const key = Object.entries(NODE_CAPACITY_QUERIES).find(
        ([, q]) => q === params.query
      )?.[0];
      const values: Record<string, string> = {
        cpu: '0.5',
        memory: '0.6',
        disk: '0.2',
        pods: '9',
        failingPods: '1',
      };
      const value = values[key ?? ''];
      return Promise.resolve({
        data: { data: { result: [sample('a', 'n1', value ?? '0')] } },
      });
    });

    const rows = await getNodeCapacity();

    expect(get).toHaveBeenCalledTimes(5);
    expect(get).toHaveBeenCalledWith(
      '/datasources/proxy/uid/PA58DA793C7250F1B/api/v1/query',
      { params: { query: NODE_CAPACITY_QUERIES.cpu } }
    );
    expect(rows).toEqual([
      {
        cluster: 'a',
        node: 'n1',
        cpu: 0.5,
        memory: 0.6,
        disk: 0.2,
        pods: 9,
        failingPods: 1,
      },
    ]);
  });

  it('escapes the instance regular expression for PromQL', () => {
    expect(NODE_CAPACITY_QUERIES.cpu).toContain('"(.+):\\\\d+"');
  });

  it('rejects when a query fails', async () => {
    get.mockRejectedValue(new Error('502'));

    await expect(getNodeCapacity()).rejects.toThrow('502');
  });
});
