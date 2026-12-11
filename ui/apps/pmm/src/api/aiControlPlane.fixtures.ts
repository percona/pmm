// Dev-server only: realistic answers for the control plane API while the backend is being built.
// ?fixtures=1 falls back to these when an endpoint is missing, =all always uses them, =empty and =error show those states.
import { isAxiosError } from 'axios';

const HOUR = 3_600_000;
const iso = (agoMs: number) => new Date(Date.now() - agoMs).toISOString();

const series = (hours: number) => {
  const step = hours <= 48 ? HOUR : 24 * HOUR;
  const n = Math.round((hours * HOUR) / step);
  return Array.from({ length: n }, (_, i) => {
    const wave = 0.6 + 0.4 * Math.sin(i / 3) + (i % 7 === 3 ? 0.5 : 0);
    const runs = Math.round((step === HOUR ? 18 : 420) * wave);
    return {
      t: iso((n - i) * step),
      cost_usd: +(runs * 0.021).toFixed(3),
      runs,
      errors: Math.round(runs * (i % 9 === 4 ? 0.18 : 0.03)),
    };
  });
};

const INVENTORY = [
  {
    name: 'data-assistant',
    kind: 'governed',
    status: 'active',
    owner: 'maria.lopez@example.com',
    team: 'Data platform',
    description: 'Answers questions about orders with read-only SQL.',
    framework: 'OpenAI Agents SDK',
    models: ['gpt-4.1-mini'],
    tools: ['top_queries', 'explain', 'run_sql'],
    mcp_servers: ['pmm-app-db'],
    doors: { gateway: true, database: true },
    runs: 1284,
    errors: 31,
    error_rate: 0.024,
    cost_usd: 18.42,
    budget_usd: 25,
    spend_usd: 18.42,
    acting_for_users: ['maria.lopez@example.com', 'jo.martin@example.com'],
    last_seen: iso(4 * 60_000),
    verified: true,
  },
  {
    name: 'dba-agent',
    kind: 'governed',
    status: 'active',
    owner: 'tom.becker@example.com',
    team: 'Database operations',
    description: 'Proposes indexes and runs approved changes.',
    framework: 'LangGraph',
    models: ['claude-sonnet-4-5', 'gpt-4.1-mini'],
    tools: ['top_queries', 'explain', 'create_index'],
    mcp_servers: ['pmm-app-db'],
    doors: { gateway: true, database: true },
    runs: 212,
    errors: 9,
    error_rate: 0.042,
    cost_usd: 7.9,
    budget_usd: 10,
    spend_usd: 7.9,
    acting_for_users: ['tom.becker@example.com'],
    last_seen: iso(22 * 60_000),
    verified: true,
  },
  {
    name: 'support-bot',
    kind: 'governed',
    status: 'active',
    owner: 'ana.silva@example.com',
    team: 'Customer support',
    description: 'Drafts answers to support tickets from the knowledge base.',
    framework: 'LangChain',
    models: ['gpt-4.1-mini', 'text-embedding-3-small'],
    tools: ['search_articles'],
    mcp_servers: [],
    doors: { gateway: true, database: false },
    runs: 3920,
    errors: 412,
    error_rate: 0.105,
    cost_usd: 41.07,
    budget_usd: 50,
    spend_usd: 41.07,
    acting_for_users: ['c-1042', 'c-2077', 'c-3310'],
    last_seen: iso(60_000),
    verified: false,
  },
  {
    name: 'refund-assistant',
    kind: 'governed',
    status: 'blocked',
    owner: 'li.wei@example.com',
    team: 'Developer tools',
    description: 'Answers questions about internal docs.',
    framework: 'LlamaIndex',
    models: ['gpt-4.1-mini'],
    tools: [],
    mcp_servers: [],
    doors: { gateway: true, database: false },
    runs: 61,
    errors: 61,
    error_rate: 1,
    cost_usd: 5,
    budget_usd: 5,
    spend_usd: 5,
    acting_for_users: ['c-1042'],
    last_seen: iso(30 * HOUR),
    verified: false,
  },
  {
    name: 'claude-code',
    kind: 'observed',
    status: 'active',
    owner: '',
    team: '',
    description: '',
    framework: 'Claude Code',
    models: ['claude-sonnet-4-5', 'claude-haiku-4-5'],
    tools: ['Bash', 'Edit', 'Read', 'mcp__pmm__explain'],
    mcp_servers: ['github', 'pmm'],
    doors: { gateway: false, database: true },
    runs: 540,
    errors: 12,
    error_rate: 0.022,
    cost_usd: 96.3,
    budget_usd: null,
    spend_usd: null,
    acting_for_users: ['dev.kim@example.com', 'maria.lopez@example.com'],
    last_seen: iso(9 * 60_000),
    verified: false,
  },
  {
    name: 'cursor',
    kind: 'observed',
    status: 'idle',
    owner: '',
    team: '',
    description: '',
    framework: 'Cursor',
    models: ['gpt-4.1'],
    tools: ['edit_file', 'run_terminal_cmd'],
    mcp_servers: [],
    doors: { gateway: false, database: false },
    runs: 38,
    errors: 0,
    error_rate: 0,
    cost_usd: 0,
    budget_usd: null,
    spend_usd: null,
    acting_for_users: ['li.wei@example.com'],
    last_seen: iso(3 * 24 * HOUR),
    verified: false,
  },
  {
    name: 'crm-vendor-agent',
    kind: 'observed',
    status: 'active',
    owner: 'sales-ops@example.com',
    team: 'Sales operations',
    description: 'A vendor agent that updates CRM records.',
    framework: 'OpenTelemetry GenAI',
    models: ['gpt-4o'],
    tools: ['update_account'],
    mcp_servers: [],
    doors: { gateway: false, database: false },
    runs: 730,
    errors: 22,
    error_rate: 0.03,
    cost_usd: 0,
    budget_usd: null,
    spend_usd: null,
    acting_for_users: [],
    last_seen: iso(45 * 60_000),
    verified: false,
  },
];

const ACTIONS = [
  [
    'data-assistant',
    'maria.lopez@example.com',
    'run_sql',
    'shop',
    'read',
    'SELECT status, count(*) FROM orders WHERE created_at > now() - interval $1 GROUP BY status',
    6,
    41,
    'auto',
    '',
    null,
    'b3c1f0a8e2d94c7f9a1b2c3d4e5f6a7b',
    '5872318245511906000',
    'pmm-tools',
    3,
  ],
  [
    'dba-agent',
    'tom.becker@example.com',
    'create_index',
    'shop',
    'ddl',
    'CREATE INDEX CONCURRENTLY orders_customer_id_idx ON orders (customer_id)',
    null,
    18_320,
    'approved',
    'admin',
    41,
    'a1f0c2b3d4e5f60718293a4b5c6d7e8f',
    '',
    'pmm-tools',
    14,
  ],
  [
    'dba-agent',
    'tom.becker@example.com',
    'run_sql',
    'shop',
    'write',
    'DELETE FROM sessions WHERE expires_at < now()',
    null,
    null,
    'pending',
    '',
    44,
    'c4d5e6f708192a3b4c5d6e7f8091a2b3',
    '',
    'pmm-tools',
    7,
  ],
  [
    'claude-code',
    'dev.kim@example.com',
    'explain',
    'shop',
    'read',
    'EXPLAIN SELECT * FROM order_items WHERE sku = $1',
    1,
    12,
    'auto',
    '',
    null,
    'd1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6',
    '3301456987220019000',
    'pmm-tools',
    25,
  ],
  [
    'data-assistant',
    'jo.martin@example.com',
    'run_sql',
    'shop',
    'write',
    'UPDATE customers SET email = $1 WHERE id = $2',
    null,
    null,
    'rejected',
    'admin',
    39,
    'e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0',
    '',
    'pmm-tools',
    52,
  ],
  [
    'support-bot',
    '',
    '',
    'kb',
    'read',
    'SELECT id, title FROM articles ORDER BY embedding <=> $1 LIMIT $2',
    10,
    7,
    'auto',
    '',
    null,
    '',
    '1189034477112093000',
    'qan',
    61,
  ],
  [
    'crm-vendor-agent',
    '',
    '',
    'crm',
    'write',
    'UPDATE accounts SET tier = $1 WHERE id = $2',
    1,
    3,
    'auto',
    '',
    null,
    '',
    '7740019283746501000',
    'qan',
    75,
  ],
  [
    'dba-agent',
    'tom.becker@example.com',
    'run_sql',
    'shop',
    'ddl',
    'DROP TABLE tmp_orders_backup',
    null,
    null,
    'blocked',
    'policy',
    null,
    'f0e1d2c3b4a59687f0e1d2c3b4a59687',
    '',
    'pmm-tools',
    130,
  ],
].map(
  ([
    agent,
    acting_for,
    tool,
    database,
    kind,
    statement,
    rows,
    duration_ms,
    decision,
    decided_by,
    approval_id,
    trace_id,
    queryid,
    source,
    minutes,
  ]) => ({
    time: iso((minutes as number) * 60_000),
    agent,
    acting_for,
    tool,
    database,
    kind,
    statement,
    rows,
    duration_ms,
    decision,
    decided_by,
    approval_id,
    trace_id,
    queryid,
    source,
  })
);

const DB_ROLES = [
  {
    agent: 'data-assistant',
    role: 'agent_data_assistant',
    database: 'shop',
    service_name: 'shop-postgres',
    can_login: true,
    superuser: false,
    bypass_rls: false,
    grants: [
      { object: 'public.orders', privileges: ['SELECT', 'UPDATE', 'DELETE'] },
      { object: 'public.customers', privileges: ['SELECT', 'UPDATE'] },
      { object: 'public.order_items', privileges: ['SELECT'] },
    ],
    used: [
      { object: 'public.orders', commands: ['SELECT'] },
      { object: 'public.order_items', commands: ['SELECT'] },
    ],
    findings: [
      {
        severity: 'warning',
        text: 'Can update and delete orders but has only read them in 30 days.',
        fix_sql:
          'REVOKE UPDATE, DELETE ON public.orders FROM agent_data_assistant;',
      },
      {
        severity: 'warning',
        text: 'Can update customers but has never used it.',
        fix_sql: 'REVOKE UPDATE ON public.customers FROM agent_data_assistant;',
      },
    ],
    checked_at: iso(10 * 60_000),
  },
  {
    agent: 'dba-agent',
    role: 'agent_dba',
    database: 'shop',
    service_name: 'shop-postgres',
    can_login: true,
    superuser: true,
    bypass_rls: true,
    grants: [{ object: 'ALL TABLES', privileges: ['ALL'] }],
    used: [
      { object: 'public.orders', commands: ['SELECT', 'CREATE INDEX'] },
      { object: 'public.sessions', commands: ['SELECT'] },
    ],
    findings: [
      {
        severity: 'critical',
        text: 'Is a superuser: it can read and change everything, including other roles.',
        fix_sql: 'ALTER ROLE agent_dba NOSUPERUSER;',
      },
      {
        severity: 'critical',
        text: 'Bypasses row-level security.',
        fix_sql: 'ALTER ROLE agent_dba NOBYPASSRLS;',
      },
    ],
    checked_at: iso(10 * 60_000),
  },
  {
    agent: 'support-bot',
    role: 'agent_support',
    database: 'kb',
    service_name: 'kb-postgres',
    can_login: true,
    superuser: false,
    bypass_rls: false,
    grants: [{ object: 'public.articles', privileges: ['SELECT'] }],
    used: [{ object: 'public.articles', commands: ['SELECT'] }],
    findings: [],
    checked_at: iso(10 * 60_000),
  },
];

const ALERTS = [
  {
    id: 17,
    rule: 'error_rate',
    severity: 'critical',
    agent: 'support-bot',
    title: 'Error rate is 18%',
    detail:
      '74 of 412 runs failed in the last 15 minutes; the threshold is 20% of at least 5 runs.',
    state: 'firing',
    started_at: iso(38 * 60_000),
    resolved_at: null,
    acknowledged_by: '',
  },
  {
    id: 16,
    rule: 'budget',
    severity: 'warning',
    agent: 'data-assistant',
    title: 'Spent 74% of its budget',
    detail: '$18.42 of $25.00.',
    state: 'firing',
    started_at: iso(2 * HOUR),
    resolved_at: null,
    acknowledged_by: 'admin',
  },
  {
    id: 15,
    rule: 'new_agent',
    severity: 'info',
    agent: 'crm-vendor-agent',
    title: 'New agent seen',
    detail: 'First telemetry from crm-vendor-agent. It is observed only.',
    state: 'firing',
    started_at: iso(5 * HOUR),
    resolved_at: null,
    acknowledged_by: '',
  },
  {
    id: 12,
    rule: 'blocked_call',
    severity: 'warning',
    agent: 'dba-agent',
    title: 'Blocked a DROP TABLE',
    detail: 'The statement was refused by the approval policy.',
    state: 'resolved',
    started_at: iso(26 * HOUR),
    resolved_at: iso(25 * HOUR),
    acknowledged_by: 'admin',
  },
  {
    id: 9,
    rule: 'budget',
    severity: 'critical',
    agent: 'refund-assistant',
    title: 'Budget used up',
    detail: '$5.00 of $5.00. The gateway refuses its calls.',
    state: 'resolved',
    started_at: iso(3 * 24 * HOUR),
    resolved_at: iso(30 * HOUR),
    acknowledged_by: '',
  },
];

const SETTINGS = {
  gateway: {
    kind: 'litellm',
    url: 'http://litellm.internal:4000',
    public_url: '',
    admin_key_set: true,
    source: 'settings',
    agent_urls: {
      internal: 'http://litellm.internal:4000',
      public: 'https://llm.example.com',
    },
    needed_models: ['gpt-4.1-mini', 'claude-sonnet-4-5', 'qwen-3-32b'],
    changed_at: iso(3 * 24 * HOUR),
    status: {
      reachable: true,
      models: [
        'gpt-4.1-mini',
        'gpt-4o',
        'claude-sonnet-4-5',
        'text-embedding-3-small',
      ],
      error: '',
    },
  },
  content: {
    store_content: false,
    masking_rules: [
      {
        name: 'email',
        pattern: '[\\w.+-]+@[\\w-]+\\.[\\w.]+',
        replacement: '<email>',
        enabled: true,
      },
      {
        name: 'card number',
        pattern: '\\b(?:\\d[ -]?){13,19}\\b',
        replacement: '<card>',
        enabled: true,
      },
      {
        name: 'IBAN',
        pattern: '\\b[A-Z]{2}\\d{2}[A-Z0-9]{11,30}\\b',
        replacement: '<iban>',
        enabled: true,
      },
      {
        name: 'phone',
        pattern: '\\+?\\d[\\d ()-]{7,}\\d',
        replacement: '<phone>',
        enabled: true,
      },
    ],
  },
  alerts: {
    budget_percent: 80,
    error_rate_percent: 20,
    min_runs: 5,
    window_minutes: 15,
    new_agents: true,
    blocked_calls: true,
  },
  export: {
    webhook_url: '',
    format: 'json',
    token_set: false,
    events: { audit: true, alerts: true },
  },
};

const PEOPLE = [
  ['dev.kim@example.com', 'Platform', 84, 212.4, 48_200_000, 18_420, 96, 2_940],
  [
    'maria.lopez@example.com',
    'Data platform',
    61,
    148.9,
    31_900_000,
    9_310,
    54,
    2_115,
  ],
  [
    'tom.becker@example.com',
    'Database operations',
    37,
    92.15,
    20_400_000,
    4_870,
    31,
    1_280,
  ],
  ['jo.martin@example.com', 'Platform', 22, 41.6, 9_800_000, 2_105, 12, 610],
  ['li.wei@example.com', 'Developer tools', 9, 12.3, 2_600_000, 640, 3, 190],
];

const USAGE = (days: number) => ({
  people: PEOPLE.map(
    ([
      user,
      team,
      sessions,
      cost_usd,
      tokens,
      lines_added,
      commits,
      active_minutes,
    ]) => ({
      user,
      team,
      sessions,
      cost_usd,
      tokens,
      lines_added,
      commits,
      active_minutes,
    })
  ),
  teams: [
    { team: 'Platform', people: 2, cost_usd: 254 },
    { team: 'Data platform', people: 1, cost_usd: 148.9 },
    { team: 'Database operations', people: 1, cost_usd: 92.15 },
    { team: 'Developer tools', people: 1, cost_usd: 12.3 },
  ],
  repos: [
    { repo: 'percona/pmm', people: 4, cost_usd: 301.2 },
    { repo: 'shop/backend', people: 2, cost_usd: 118.4 },
    { repo: 'shop/infra', people: 1, cost_usd: 37.75 },
  ],
  series: Array.from({ length: days }, (_, i) => ({
    t: iso((days - i) * 24 * HOUR),
    cost_usd: +(
      8 +
      9 * Math.abs(Math.sin(i / 2.5)) +
      (i % 7 < 2 ? -5 : 0)
    ).toFixed(2),
    sessions: Math.max(1, Math.round(6 + 4 * Math.sin(i / 2.5))),
  })),
  models: [
    { model: 'claude-sonnet-4-5', cost_usd: 401.3 },
    { model: 'claude-haiku-4-5', cost_usd: 55.05 },
  ],
  tools: [
    { name: 'Bash', calls: 9_412 },
    { name: 'Read', calls: 7_980 },
    { name: 'Edit', calls: 4_112 },
    { name: 'Grep', calls: 2_870 },
    { name: 'Write', calls: 640 },
  ],
  skills: [
    { name: 'pmm-fix', calls: 41 },
    { name: 'pmm-pr', calls: 38 },
    { name: 'test-cases', calls: 12 },
  ],
  mcp: [
    { name: 'github', calls: 1_204 },
    { name: 'pmm', calls: 388 },
    { name: 'atlassian', calls: 97 },
  ],
});

const num = (params: unknown, key: string, fallback: number) => {
  const v = Number((params as Record<string, unknown> | undefined)?.[key]);
  return Number.isFinite(v) && v > 0 ? v : fallback;
};

const totals = (actions: typeof ACTIONS) => ({
  reads: actions.filter((a) => a.kind === 'read').length,
  writes: actions.filter((a) => a.kind === 'write').length,
  ddl: actions.filter((a) => a.kind === 'ddl').length,
  pending: actions.filter((a) => a.decision === 'pending').length,
  rejected: actions.filter((a) => a.decision === 'rejected').length,
});

const fixture = (path: string, params: unknown, empty: boolean): unknown => {
  const p = (params ?? {}) as Record<string, string>;
  if (path.startsWith('POST ') || path.startsWith('PUT ')) {
    if (path === 'POST settings/export/test') {
      return { ok: true, status: 200, error: '' };
    }
    if (path.startsWith('POST db-roles/')) {
      return {
        applied: (params as { statements?: string[] })?.statements ?? [],
      };
    }
    if (path === 'PUT settings') {
      return SETTINGS;
    }
    return {};
  }
  switch (path) {
    case 'overview': {
      const hours = num(params, 'hours', 24);
      if (empty) {
        return {
          window_hours: hours,
          agents: { governed: 0, observed: 0, blocked: 0 },
          series: [],
          top_agents: [],
        };
      }
      const s = series(hours);
      const scale = hours / 24;
      return {
        window_hours: hours,
        agents: { governed: 4, observed: 3, blocked: 1 },
        runs: s.reduce((n, x) => n + x.runs, 0),
        errors: s.reduce((n, x) => n + x.errors, 0),
        cost_usd: +s.reduce((n, x) => n + x.cost_usd, 0).toFixed(2),
        firing_alerts: 3,
        pending_approvals: 1,
        data_actions: {
          reads: Math.round(1840 * scale),
          writes: Math.round(23 * scale),
        },
        series: s,
        top_agents: INVENTORY.slice()
          .sort((a, b) => b.runs - a.runs)
          .slice(0, 5)
          .map((a) => ({
            name: a.name,
            kind: a.kind,
            runs: Math.round((a.runs * scale) / 7),
            cost_usd: +((a.cost_usd * scale) / 7).toFixed(2),
            error_rate: a.error_rate,
          })),
      };
    }
    case 'inventory':
      return { agents: empty ? [] : INVENTORY };
    case 'data-actions': {
      if (empty) {
        return { actions: [], totals: totals([]) };
      }
      const actions = ACTIONS.filter(
        (a) =>
          (!p.agent || a.agent === p.agent) && (!p.kind || a.kind === p.kind)
      );
      return { actions, totals: totals(actions) };
    }
    case 'db-roles':
      return { roles: empty ? [] : DB_ROLES };
    case 'alerts':
      return {
        alerts: empty
          ? []
          : ALERTS.filter((a) => p.state !== 'firing' || a.state === 'firing'),
      };
    case 'settings':
      return SETTINGS;
    case 'db-access':
      return empty
        ? { admin: {}, agent_roles: [] }
        : {
            admin: { '*': 'pmm_agent_admin' },
            agent_roles: ['agent_data_assistant', 'agent_dba'],
          };
    case 'usage':
      return empty
        ? {
            people: [],
            teams: [],
            repos: [],
            series: [],
            models: [],
            tools: [],
            skills: [],
            mcp: [],
          }
        : USAGE(num(params, 'days', 30));
    default:
      return undefined;
  }
};

export const withFixture = async <T>(
  mode: string,
  path: string,
  params: unknown,
  real: () => Promise<T>
): Promise<T> => {
  if (mode === 'error') {
    throw new Error('Fixture error');
  }
  const canned = fixture(path, params, mode === 'empty');
  if (canned === undefined) {
    return real();
  }
  if (mode === 'all' || mode === 'empty') {
    await new Promise((r) => setTimeout(r, 300));
    return canned as T;
  }
  try {
    return await real();
  } catch (e) {
    if (isAxiosError(e) && [404, 405, 501].includes(e.response?.status ?? 0)) {
      return canned as T;
    }
    throw e;
  }
};
