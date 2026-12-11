import {
  getOverview,
  listInventory,
  toRawSettingsUpdate,
  toSettings,
  updateSettings,
} from './aiControlPlane';

const { get, put } = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }));

vi.mock('./api', () => ({
  aiGovernanceApi: {
    get,
    post: vi.fn(),
    put,
    defaults: { baseURL: '/v1/ai-agents/' },
  },
}));

describe('aiControlPlane API', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('maps the inventory, with its doors and times', async () => {
    get.mockResolvedValue({
      data: {
        agents: [
          {
            name: 'claude-code',
            kind: 'observed',
            mcp_servers: ['pmm'],
            doors: { database: true },
            runs: 10,
            errors: 1,
            last_seen: '2026-12-11T10:00:00Z',
          },
        ],
      },
    });

    const [agent] = await listInventory();

    expect(get).toHaveBeenCalledWith('inventory', { params: { days: 7 } });
    expect(agent.doors).toEqual({ gateway: false, database: true });
    expect(agent.mcpServers).toEqual(['pmm']);
    expect(agent.errorRate).toBeCloseTo(0.1);
    expect(agent.lastSeen).toBe(Date.parse('2026-12-11T10:00:00Z'));
    expect(agent.status).toBe('active');
  });

  it('reads an error rate sent as a percentage', async () => {
    get.mockResolvedValue({
      data: { agents: [{ name: 'a', kind: 'governed', error_rate: 25 }] },
    });

    expect((await listInventory())[0].errorRate).toBe(0.25);
  });

  it('maps the overview series and drops points without a time', async () => {
    get.mockResolvedValue({
      data: {
        runs: 3,
        series: [
          { t: '2026-12-11T10:00:00Z', cost_usd: 1.5, runs: 3 },
          { t: 'not a time', runs: 1 },
        ],
      },
    });

    const overview = await getOverview(24);

    expect(get).toHaveBeenCalledWith('overview', { params: { hours: 24 } });
    expect(overview.windowHours).toBe(24);
    expect(overview.series).toEqual([
      {
        t: Date.parse('2026-12-11T10:00:00Z'),
        costUsd: 1.5,
        runs: 3,
        errors: 0,
      },
    ]);
  });

  it('keeps content off by default', () => {
    expect(toSettings({}).content.storeContent).toBe(false);
  });

  it('sends a secret only when one is typed', async () => {
    put.mockResolvedValue({ data: {} });

    await updateSettings({ gateway: { url: 'http://gw:4000', adminKey: '' } });

    expect(put).toHaveBeenCalledWith('settings', {
      gateway: { url: 'http://gw:4000' },
    });
    expect(
      toRawSettingsUpdate({ export: { token: 'secret', format: 'splunk_hec' } })
    ).toEqual({ export: { token: 'secret', format: 'splunk_hec' } });
  });
});
