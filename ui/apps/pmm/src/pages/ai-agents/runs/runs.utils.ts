import type {
  RunDetail,
  RunSpan,
  RunStatus,
  RunStep,
  StepFact,
  StepKind,
} from 'types/agentRuns.types';

const WAIT_STEP_MIN_MS = 1000;

const LLM_OPERATIONS = ['chat', 'text_completion', 'generate_content'];
const FILE_TOOLS = [
  'Read',
  'Edit',
  'Write',
  'MultiEdit',
  'NotebookEdit',
  'NotebookRead',
];
const SEARCH_TOOLS = ['Glob', 'Grep', 'LS'];
const SUBAGENT_TOOLS = ['Agent', 'Task'];

const COMMAND_CLASSES: Record<string, string> = {
  vcs: 'version control',
  file_search: 'file search',
  fs_mutation: 'changes files',
  fs_read: 'reads files',
  file_read: 'reads files',
  lang_runtime: 'runs a script',
  shell_builtin: 'shell',
  text_transform: 'text processing',
  network: 'network',
  package_manager: 'package manager',
  build: 'build',
  test: 'tests',
};

const STOP_REASONS: Record<string, string> = {
  tool_use: 'chose a tool',
  tool_calls: 'chose a tool',
  end_turn: 'answered',
  stop: 'answered',
  max_tokens: 'hit the token limit',
  length: 'hit the token limit',
};

const QUERY_SOURCES: Record<string, string> = {
  sdk: '',
  repl_main_thread: '',
  agent_classifier: 'classifier',
  compact: 'context compaction',
};

export const isGatewaySpan = (span: Pick<RunSpan, 'service'>) =>
  span.service.startsWith('llm-gateway');

const isRootSpan = (span: RunSpan) =>
  span.name === 'claude_code.interaction' ||
  span.name.startsWith('invoke_agent') ||
  span.attrs['gen_ai.operation.name'] === 'invoke_agent';

const op = (span: RunSpan) => span.attrs['gen_ai.operation.name'] ?? '';

const toNumber = (v?: string) => {
  const n = Number(v);
  return v && Number.isFinite(n) ? n : 0;
};

const basename = (path: string) =>
  path.split('/').filter(Boolean).pop() ?? path;

const dirname = (path: string) => {
  const parts = path.split('/');
  parts.pop();
  return parts.join('/');
};

const oneLine = (text: string) => text.replace(/\s+/g, ' ').trim();

/** A command's first meaningful part: `cd <dir> &&` and `VAR=...;` prefixes say nothing about what it did. */
export const summarizeCommand = (command: string): string => {
  const parts = command
    .split(/\s*(?:&&|;|\n)\s*/)
    .map((p) => p.trim())
    .filter(Boolean);
  const meaningful = parts.findIndex(
    (p) => !/^cd(\s|$)/.test(p) && !/^[A-Za-z_][A-Za-z0-9_]*=\S*$/.test(p)
  );
  const index = meaningful === -1 ? 0 : meaningful;
  const first = oneLine(parts[index] ?? command);

  return index < parts.length - 1 ? `${first} …` : first;
};

/** `mcp__github__get_file_contents` → server github, tool get_file_contents. */
export const parseMcpToolName = (
  name: string
): { server: string; tool: string } | null => {
  if (!name.startsWith('mcp__')) {
    return null;
  }

  const [, server = '', ...rest] = name.split('__');

  return { server, tool: rest.join('__') };
};

/** The gateway names an MCP tool `<server>-<tool>`. */
const parseGatewayToolName = (name: string) => {
  const dash = name.indexOf('-');

  return dash > 0
    ? { server: name.slice(0, dash), tool: name.slice(dash + 1) }
    : { server: '', tool: name };
};

const statusError = (span: RunSpan): string | null => {
  const { attrs } = span;
  const httpStatus = toNumber(attrs['http.response.status_code']);

  if (
    span.statusCode === 'Error' ||
    span.statusCode === 'STATUS_CODE_ERROR' ||
    attrs.success === 'false' ||
    attrs['mcp.result'] === 'error' ||
    httpStatus >= 400
  ) {
    return (
      attrs.error ||
      attrs['error.message'] ||
      span.statusMessage ||
      attrs['error.type'] ||
      attrs.error_class ||
      (httpStatus >= 400 ? `HTTP ${httpStatus}` : 'Failed')
    );
  }

  return null;
};

const fact = (
  label: string,
  value: string | number | undefined,
  code = false
): StepFact[] =>
  value === undefined || value === '' || value === 0
    ? []
    : [{ label, value: String(value), ...(code ? { code } : {}) }];

const newStep = (
  span: RunSpan,
  kind: StepKind,
  label: string,
  detail = ''
): RunStep => ({
  id: span.spanId,
  kind,
  label,
  detail,
  startUs: span.startUs,
  endUs: span.startUs + span.durationUs,
  error: statusError(span),
  flag: null,
  inputTokens: 0,
  outputTokens: 0,
  cacheReadTokens: 0,
  cost: null,
  waitedMs: 0,
  facts: [],
  attrs: { ...span.attrs },
  service: span.service,
  spanName: span.name,
  children: [],
});

const llmStep = (span: RunSpan): RunStep => {
  const { attrs } = span;
  const claude = span.name === 'claude_code.llm_request';
  const model = claude ? attrs.model : attrs['gen_ai.request.model'];
  const embedding = op(span) === 'embeddings';
  const stop = claude
    ? attrs.stop_reason
    : (() => {
        try {
          const reasons: unknown = JSON.parse(
            attrs['gen_ai.response.finish_reasons'] || '[]'
          );
          return Array.isArray(reasons) ? String(reasons[0] ?? '') : '';
        } catch {
          return '';
        }
      })();
  const source = attrs.query_source_safe ?? '';
  const sourceLabel =
    source in QUERY_SOURCES
      ? QUERY_SOURCES[source]
      : source.startsWith('agent.')
        ? ''
        : source;
  const detail = [sourceLabel, stop ? (STOP_REASONS[stop] ?? stop) : '']
    .filter(Boolean)
    .join(' · ');
  const step = newStep(
    span,
    embedding ? 'embedding' : 'llm',
    `${embedding ? 'Embedding' : 'Model call'}: ${model || span.name}`,
    detail
  );

  step.inputTokens = toNumber(
    claude ? attrs.input_tokens : attrs['gen_ai.usage.input_tokens']
  );
  step.outputTokens = toNumber(
    claude ? attrs.output_tokens : attrs['gen_ai.usage.output_tokens']
  );
  step.cacheReadTokens = toNumber(attrs.cache_read_tokens);
  step.facts = [
    ...fact('Model', model),
    ...fact('Outcome', stop ? (STOP_REASONS[stop] ?? stop) : ''),
    ...fact('Input tokens', step.inputTokens.toLocaleString('en-US')),
    ...fact('Output tokens', step.outputTokens.toLocaleString('en-US')),
    ...fact(
      'Cache read tokens',
      step.cacheReadTokens ? step.cacheReadTokens.toLocaleString('en-US') : ''
    ),
    ...fact(
      'Cache write tokens',
      toNumber(attrs.cache_creation_tokens)
        ? toNumber(attrs.cache_creation_tokens).toLocaleString('en-US')
        : ''
    ),
    ...fact(
      'Time to first token',
      attrs.ttft_ms ? formatDuration(toNumber(attrs.ttft_ms)) : ''
    ),
    ...fact('Called for', sourceLabel || source),
    ...fact('Effort', attrs.effort),
    ...fact('Max tokens', attrs['gen_ai.request.max_tokens']),
    ...fact('Temperature', attrs['gen_ai.request.temperature']),
  ];

  return step;
};

const claudeToolStep = (span: RunSpan): RunStep => {
  const { attrs } = span;
  const name = attrs.tool_name || 'Tool';
  const mcp = parseMcpToolName(name);
  const file = attrs.file_path ?? '';

  if (mcp) {
    const server = attrs['anthropic.mcp.server.name'] || mcp.server;
    const step = newStep(span, 'mcp', `MCP ${server}: ${mcp.tool}`);
    step.facts = [...fact('MCP server', server), ...fact('Tool', mcp.tool)];
    return step;
  }

  if (name === 'Skill') {
    return newStep(
      span,
      'skill',
      attrs.skill_name ? `Skill ${attrs.skill_name}` : 'Skill'
    );
  }

  if (SUBAGENT_TOOLS.includes(name)) {
    const step = newStep(
      span,
      'subagent',
      `Subagent ${attrs.subagent_type || name}`
    );
    step.facts = fact('Subagent type', attrs.subagent_type);
    return step;
  }

  if (name === 'Bash') {
    const command = attrs.full_command ?? '';
    const argv0 =
      attrs.bash_argv0 && attrs.bash_argv0 !== 'other' ? attrs.bash_argv0 : '';
    const cls = attrs.bash_command_class ?? '';
    const step = newStep(
      span,
      'bash',
      command
        ? `Bash: ${summarizeCommand(command)}`
        : argv0
          ? `Bash: ${argv0}`
          : 'Bash command',
      COMMAND_CLASSES[cls] ?? (cls === 'other' ? '' : cls.replace(/_/g, ' '))
    );
    step.facts = [
      ...fact('Command', command, true),
      ...fact('Program', argv0),
      ...fact('Kind', COMMAND_CLASSES[cls] ?? cls),
    ];
    return step;
  }

  if (FILE_TOOLS.includes(name) || SEARCH_TOOLS.includes(name)) {
    const step = newStep(
      span,
      'file',
      file ? `${name} ${basename(file)}` : name,
      file ? dirname(file) : ''
    );
    step.facts = fact('File', file, true);
    return step;
  }

  return newStep(span, 'tool', name);
};

const genAiToolStep = (span: RunSpan, viaGatewayMcp: boolean): RunStep => {
  const { attrs } = span;
  const name =
    attrs['gen_ai.tool.name'] ||
    span.name.replace(/^execute_tool\s*/, '') ||
    'Tool';
  const sql = attrs['db.query.text'] ?? '';
  const mcp = viaGatewayMcp || !!attrs['mcp.result'];
  let step: RunStep;

  if (mcp) {
    const { server, tool } = parseGatewayToolName(name);
    step = newStep(
      span,
      'mcp',
      server ? `MCP ${server}: ${tool}` : `MCP ${tool}`
    );
    step.facts = [...fact('MCP server', server), ...fact('Tool', tool)];
  } else {
    step = newStep(span, sql ? 'sql' : 'tool', name, sql ? oneLine(sql) : '');
    step.facts = fact('Tool', name);
  }

  step.facts.push(
    ...fact('SQL', sql, true),
    ...fact('Rows returned', attrs['db.response.returned_rows']),
    ...fact('Database', attrs['db.system.name']),
    ...fact('Arguments', attrs['mcp.tool.arguments'], true),
    ...fact('Documents found', attrs['rag.doc_ids'])
  );

  const result = attrs['mcp.result'];

  if (result === 'pending_approval') {
    step.flag = 'Needs approval';
  } else if (result && result !== 'ok' && result !== 'error') {
    step.flag = result.replace(/_/g, ' ');
  }

  step.facts.push(...fact('Result', result?.replace(/_/g, ' ')));

  return step;
};

const gatewayStep = (span: RunSpan): RunStep => {
  const model = span.attrs['gen_ai.request.model'] ?? '';

  if (model.startsWith('MCP: ')) {
    const { server, tool } = parseGatewayToolName(model.slice(5));
    const step = newStep(
      span,
      'mcp',
      server ? `MCP ${server}: ${tool}` : `MCP ${tool}`,
      'through the gateway'
    );
    step.facts = [...fact('MCP server', server), ...fact('Tool', tool)];
    mergeGatewayCall(step, span);
    return step;
  }

  const step = newStep(
    span,
    span.attrs['llm.request.type'] === 'aembedding' ? 'embedding' : 'llm',
    `Model call: ${span.attrs['litellm.model_group'] || model}`,
    'through the gateway'
  );
  step.inputTokens = toNumber(span.attrs['gen_ai.usage.input_tokens']);
  step.outputTokens = toNumber(span.attrs['gen_ai.usage.output_tokens']);
  step.facts = [
    ...fact('Input tokens', step.inputTokens.toLocaleString('en-US')),
    ...fact('Output tokens', step.outputTokens.toLocaleString('en-US')),
  ];
  mergeGatewayCall(step, span);

  return step;
};

/** What the gateway adds to a step: the real model behind the alias, the price and the key it ran under. */
const mergeGatewayCall = (step: RunStep, span: RunSpan) => {
  const { attrs } = span;
  const cost = attrs['gen_ai.cost.total_cost'];

  if (cost !== undefined && cost !== '') {
    step.cost = (step.cost ?? 0) + toNumber(cost);
  }

  const provider = attrs['litellm.provider.model'] ?? '';

  if (provider && !provider.startsWith('MCP')) {
    step.facts.push({ label: 'Provider model', value: provider });
  }

  step.facts.push(
    ...fact('Gateway key', attrs['metadata.user_api_key_alias']),
    ...fact('Served by', attrs['server.address']),
    ...fact(
      'Gateway cache hit',
      attrs['litellm.cache_hit'] === 'true' ? 'yes' : ''
    )
  );

  for (const [key, value] of Object.entries(attrs)) {
    step.attrs[`gateway.${key}`] = value;
  }
};

interface Tree {
  byId: Map<string, RunSpan>;
  children: Map<string, RunSpan[]>;
}

const childrenOf = (tree: Tree, span: RunSpan) =>
  tree.children.get(span.spanId) ?? [];

const descendants = (tree: Tree, span: RunSpan): RunSpan[] =>
  childrenOf(tree, span).flatMap((c) => [c, ...descendants(tree, c)]);

/** Gateway spans under a step describe that step; only its model or MCP call and any failure matter. */
const absorbGateway = (tree: Tree, step: RunStep, span: RunSpan) => {
  for (const s of [span, ...descendants(tree, span)]) {
    if (s.name === 'litellm_request') {
      mergeGatewayCall(step, s);
    }

    const error = statusError(s);

    if (error && !step.error) {
      step.error = error;
    }
  }
};

const buildSteps = (tree: Tree, spans: RunSpan[]): RunStep[] =>
  spans.flatMap((span) => buildStep(tree, span));

const buildStep = (tree: Tree, span: RunSpan): RunStep[] => {
  const kids = childrenOf(tree, span);

  if (span.name === 'claude_code.tool') {
    const step = claudeToolStep(span);
    const before: RunStep[] = [];

    for (const child of kids) {
      if (child.name === 'claude_code.tool.blocked_on_user') {
        const waited = child.durationUs / 1000;
        step.waitedMs += waited;
        step.facts.push(
          ...fact(
            'Permission',
            [
              child.attrs.decision,
              child.attrs.source &&
                `(${child.attrs.source.replace(/_/g, ' ')})`,
            ]
              .filter(Boolean)
              .join(' ')
          ),
          ...fact('Waited for permission', formatDuration(waited))
        );

        if (waited >= WAIT_STEP_MIN_MS) {
          const wait = newStep(
            child,
            'wait',
            'Waiting for permission',
            [child.attrs.decision, child.attrs.source?.replace(/_/g, ' ')]
              .filter(Boolean)
              .join(' · ')
          );
          before.push(wait);
        }
      } else if (child.name === 'claude_code.tool.execution') {
        const error = statusError(child);

        if (error) {
          step.error = error;
        }

        step.children.push(...buildSteps(tree, childrenOf(tree, child)));
      } else {
        step.children.push(...buildStep(tree, child));
      }
    }

    if (step.kind === 'subagent') {
      finishGroup(step);
    }

    return [...before, step];
  }

  if (span.name === 'claude_code.llm_request') {
    return [llmStep(span)];
  }

  if (
    !isGatewaySpan(span) &&
    (op(span) === 'invoke_agent' || span.name.startsWith('invoke_agent'))
  ) {
    const step = newStep(
      span,
      'subagent',
      `Subagent ${span.attrs['gen_ai.agent.name'] || span.name.replace(/^invoke_agent\s*/, '')}`
    );
    step.children = buildSteps(tree, kids);
    finishGroup(step);
    return [step];
  }

  if (
    !isGatewaySpan(span) &&
    (LLM_OPERATIONS.includes(op(span)) ||
      op(span) === 'embeddings' ||
      /^(chat|embeddings) /.test(span.name))
  ) {
    const step = llmStep(span);
    kids.forEach((k) => absorbGateway(tree, step, k));
    return [step];
  }

  if (
    !isGatewaySpan(span) &&
    (op(span) === 'execute_tool' || span.name.startsWith('execute_tool'))
  ) {
    const viaMcp = kids.some((k) =>
      [k, ...descendants(tree, k)].some(
        (s) =>
          s.name.startsWith('tools/call') ||
          (s.attrs['gen_ai.request.model'] ?? '').startsWith('MCP: ')
      )
    );
    const step = genAiToolStep(span, viaMcp);
    kids.forEach((k) => {
      if (isGatewaySpan(k)) {
        absorbGateway(tree, step, k);
      } else {
        step.children.push(...buildStep(tree, k));
      }
    });
    return [step];
  }

  if (isGatewaySpan(span)) {
    if (
      span.name === 'litellm_request' &&
      span.attrs['gen_ai.request.model'] &&
      span.attrs['gen_ai.request.model'] !== 'MCP: list_tools'
    ) {
      return [gatewayStep(span)];
    }

    return buildSteps(tree, kids);
  }

  if (span.name.startsWith('claude_code.')) {
    return buildSteps(tree, kids);
  }

  const step = newStep(span, 'span', span.name, span.service);
  step.children = buildSteps(tree, kids);
  return [step];
};

const finishGroup = (step: RunStep) => {
  const all = flattenSteps(step.children);
  const end = Math.max(step.endUs, ...all.map((s) => s.endUs));
  const count = all.filter((s) => s.kind !== 'wait').length;

  step.endUs = end;
  step.label = `${step.label} (${count} ${count === 1 ? 'step' : 'steps'})`;
  step.inputTokens = sum(all, 'inputTokens');
  step.outputTokens = sum(all, 'outputTokens');
  step.cacheReadTokens = sum(all, 'cacheReadTokens');
  const costs = all.filter((s) => s.cost !== null);
  step.cost = costs.length
    ? costs.reduce((n, s) => n + (s.cost ?? 0), 0)
    : null;
};

const sum = (
  steps: RunStep[],
  key: 'inputTokens' | 'outputTokens' | 'cacheReadTokens'
) => steps.reduce((n, s) => n + s[key], 0);

export const flattenSteps = (steps: RunStep[]): RunStep[] =>
  steps.flatMap((s) => [s, ...flattenSteps(s.children)]);

const byStart = (a: { startUs: number }, b: { startUs: number }) =>
  a.startUs - b.startUs;

const overlaps = (a: RunStep, b: RunStep) =>
  a.startUs <= b.endUs && b.startUs <= a.endUs;

/**
 * The gateway can report an agent's MCP call under the agent's root while the agent reports the same call itself;
 * the agent's step keeps its place and takes the gateway's details.
 */
const mergeGatewayDuplicates = (steps: RunStep[]): RunStep[] => {
  const own = steps.filter((s) => !isGatewaySpan(s));

  return steps.filter((step) => {
    if (!isGatewaySpan(step)) {
      return true;
    }

    const twin = own.find(
      (s) => s.kind === step.kind && s.label === step.label && overlaps(s, step)
    );

    if (!twin) {
      return true;
    }

    if (step.cost !== null) {
      twin.cost = (twin.cost ?? 0) + step.cost;
    }

    const labels = new Set(twin.facts.map((f) => f.label));
    twin.facts.push(...step.facts.filter((f) => !labels.has(f.label)));
    Object.entries(step.attrs).forEach(([k, v]) => {
      twin.attrs[k.startsWith('gateway.') ? k : `gateway.${k}`] = v;
    });

    return false;
  });
};

const sortSteps = (steps: RunStep[]): RunStep[] =>
  mergeGatewayDuplicates(steps.sort(byStart)).map((s) => ({
    ...s,
    children: sortSteps(s.children),
  }));

/** Turns a trace's spans into the steps a person reads: model calls, tools, subagents, waits and outcomes. */
export const buildRun = (
  traceId: string,
  spans: RunSpan[]
): RunDetail | null => {
  if (!spans.length) {
    return null;
  }

  const byId = new Map(spans.map((s) => [s.spanId, s]));
  const children = new Map<string, RunSpan[]>();
  const orphans: RunSpan[] = [];

  for (const span of [...spans].sort(byStart)) {
    if (span.parentSpanId && byId.has(span.parentSpanId)) {
      const list = children.get(span.parentSpanId) ?? [];
      list.push(span);
      children.set(span.parentSpanId, list);
    } else {
      orphans.push(span);
    }
  }

  const tree: Tree = { byId, children };
  const root = orphans.find(isRootSpan);
  const topLevel = root
    ? [
        ...childrenOf(tree, root),
        ...orphans.filter((o) => o !== root && !isGatewaySpan(o)),
      ]
    : orphans.filter((o) => !isGatewaySpan(o) || o.name === 'litellm_request');
  const steps = sortSteps(buildSteps(tree, topLevel));
  const all = flattenSteps(steps);

  // A gateway's own background spans can outlive the run by minutes, so only the run's spans and steps set its extent.
  const own = spans.filter((s) => !isGatewaySpan(s));
  const extent = own.length || all.length ? own : spans;
  const startUs = Math.min(
    ...extent.map((s) => s.startUs),
    ...all.map((s) => s.startUs)
  );
  const endUs = Math.max(
    ...extent.map((s) => s.startUs + s.durationUs),
    ...all.map((s) => s.endUs)
  );
  const rootAttrs = root?.attrs ?? {};
  const resource = (key: string) =>
    spans.map((s) => s.resource[key] || '').find(Boolean) ?? '';

  if (root && rootAttrs['support.escalated'] === 'true') {
    steps.push(
      outcomeStep(root, 'Escalated to a person', 'Handed the case to a human')
    );
  }

  if (root && rootAttrs['agent.blocked'] === 'true') {
    steps.push(outcomeStep(root, 'Blocked by policy', 'PMM stopped the agent'));
  }

  const errors =
    all.filter((s) => s.error).length + (root && statusError(root) ? 1 : 0);
  const costs = all.filter((s) => s.cost !== null);
  const pending = all.some((s) => s.flag === 'Needs approval');
  const escalated = rootAttrs['support.escalated'] === 'true';
  const blocked = rootAttrs['agent.blocked'] === 'true';
  const status: RunStatus = !root
    ? 'running'
    : errors
      ? 'error'
      : blocked
        ? 'blocked'
        : escalated
          ? 'escalated'
          : pending
            ? 'approval'
            : 'ok';
  const claude = spans.some((s) => s.name.startsWith('claude_code.'));
  const agent =
    rootAttrs['gen_ai.agent.name'] ||
    root?.service ||
    spans.find((s) => !isGatewaySpan(s))?.service ||
    '';
  const models = all.filter((s) => s.kind === 'llm' || s.kind === 'embedding');

  return {
    traceId,
    agent,
    kind: claude ? 'claude-code' : 'agent',
    person:
      resource('user.email') ||
      spans.map((s) => s.attrs['user.email'] || '').find(Boolean) ||
      '',
    actingFor:
      spans.map((s) => s.attrs['enduser.id'] || '').find(Boolean) ?? '',
    repo: resource('repo'),
    team: resource('team'),
    startUs,
    endUs,
    status,
    hasRoot: !!root,
    modelCalls: models.length,
    toolCalls: all.filter(
      (s) => !['llm', 'embedding', 'wait', 'outcome', 'span'].includes(s.kind)
    ).length,
    subagents: all.filter((s) => s.kind === 'subagent').length,
    inputTokens: models.reduce((n, s) => n + s.inputTokens, 0),
    outputTokens: models.reduce((n, s) => n + s.outputTokens, 0),
    cacheReadTokens: models.reduce((n, s) => n + s.cacheReadTokens, 0),
    cost: costs.length ? costs.reduce((n, s) => n + (s.cost ?? 0), 0) : null,
    errors,
    waitedMs: all.reduce((n, s) => n + s.waitedMs, 0),
    facts: [
      ...fact('Prompt version', rootAttrs['agent.prompt_version']),
      ...fact('Turns', rootAttrs['agent.turns']),
      ...fact('SQL attempts', rootAttrs['sql.attempts']),
      ...fact(
        'Retrieval hit rate',
        rootAttrs['rag.retrieval_hit_rate']
          ? `${Math.round(toNumber(rootAttrs['rag.retrieval_hit_rate']) * 100)} %`
          : ''
      ),
      ...fact(
        'Answer length',
        rootAttrs['support.answer_chars']
          ? `${rootAttrs['support.answer_chars']} characters`
          : ''
      ),
    ],
    steps,
  };
};

const outcomeStep = (root: RunSpan, label: string, detail: string): RunStep => {
  const step = newStep(root, 'outcome', label, detail);
  step.id = `${root.spanId}:${label}`;
  step.startUs = root.startUs + root.durationUs;
  step.endUs = step.startUs;
  step.error = null;
  step.flag = label;
  step.attrs = {};
  return step;
};

/** Share of the run each kind of top-level work took, for the "where the time went" bar. */
export const timeBreakdown = (run: RunDetail) => {
  const total = Math.max(1, run.endUs - run.startUs);
  const buckets: Record<'model' | 'tools' | 'wait', number> = {
    model: 0,
    tools: 0,
    wait: 0,
  };

  for (const step of run.steps) {
    const length = Math.max(0, step.endUs - step.startUs);

    if (step.kind === 'llm' || step.kind === 'embedding') {
      buckets.model += length;
    } else if (step.kind === 'wait') {
      buckets.wait += length;
    } else if (step.kind !== 'outcome') {
      buckets.tools += length - Math.min(length, step.waitedMs * 1000);
      buckets.wait += Math.min(length, step.waitedMs * 1000);
    }
  }

  const used = buckets.model + buckets.tools + buckets.wait;
  const scale = used > total ? total / used : 1;

  return {
    model: (buckets.model * scale) / total,
    tools: (buckets.tools * scale) / total,
    wait: (buckets.wait * scale) / total,
    other: Math.max(0, 1 - (used * scale) / total),
  };
};

export const formatDuration = (ms: number): string => {
  if (ms < 1) {
    return ms > 0 ? '<1 ms' : '0 ms';
  }

  if (ms < 1000) {
    return `${Math.round(ms)} ms`;
  }

  const s = ms / 1000;

  if (s < 60) {
    return `${s < 10 ? s.toFixed(1) : Math.round(s)} s`;
  }

  const m = Math.floor(s / 60);

  if (m < 60) {
    const rest = Math.round(s - m * 60);
    return rest ? `${m} min ${rest} s` : `${m} min`;
  }

  const h = Math.floor(m / 60);
  return `${h} h ${m - h * 60} min`;
};

export const formatTokens = (n: number): string => {
  if (n < 1000) {
    return String(n);
  }

  if (n < 1_000_000) {
    return `${n < 10_000 ? (n / 1000).toFixed(1) : Math.round(n / 1000)}k`;
  }

  return `${(n / 1_000_000).toFixed(1)}M`;
};

export const formatCost = (usd: number | null): string => {
  if (usd === null) {
    return '';
  }

  if (usd === 0) {
    return '$0';
  }

  if (usd < 0.0001) {
    return '<$0.0001';
  }

  return usd < 1 ? `$${usd.toPrecision(2)}` : `$${usd.toFixed(2)}`;
};

/** Short, human tool names for chips: MCP tools by server, gateway MCP tools without the server prefix. */
export const toolChipName = (name: string): string => {
  const mcp = parseMcpToolName(name);

  if (mcp) {
    return `${mcp.server}: ${mcp.tool}`;
  }

  return name;
};

/** The tools a run used, most used first: shell commands and file tools by tool, everything else by its label. */
export const toolsUsed = (steps: RunStep[]) => {
  const counts = new Map<
    string,
    { label: string; kind: StepKind; count: number }
  >();

  for (const step of flattenSteps(steps)) {
    if (['llm', 'embedding', 'wait', 'outcome', 'span'].includes(step.kind)) {
      continue;
    }

    const label =
      step.kind === 'bash'
        ? 'Bash'
        : step.kind === 'file'
          ? step.label.split(' ')[0]
          : step.kind === 'subagent'
            ? step.label.replace(/\s*\(\d+ steps?\)$/, '')
            : step.label;
    const entry = counts.get(label) ?? { label, kind: step.kind, count: 0 };

    entry.count += 1;
    counts.set(label, entry);
  }

  return [...counts.values()].sort(
    (a, b) => b.count - a.count || a.label.localeCompare(b.label)
  );
};
