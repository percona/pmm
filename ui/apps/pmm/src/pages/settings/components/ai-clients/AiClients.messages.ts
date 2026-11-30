export const Messages = {
  title: 'MCP endpoint',
  techPreview: 'Technical preview',
  switchLabel: 'Let AI clients read PMM',
  switchCaption:
    "AI clients such as Claude Code and Cursor connect to PMM's MCP endpoint. Every tool is read-only and runs with the caller's own permissions.",
  enabled: 'MCP endpoint is on.',
  disabled: 'MCP endpoint is off.',
  offHint:
    'Turn it on to see the endpoint address and how to connect a client. It answers 404 while it is off.',
  endpointLabel: 'Endpoint',
  endpointCaption:
    'The public address from Advanced settings, or the address of this browser when none is set.',
  credentialsLabel: 'Credentials',
  tokenCaption:
    'A Viewer service-account token is enough for every tool. Each token gets its own service account, which you can revoke under Users and access › Service accounts.',
  createToken: 'Create Viewer token',
  creatingToken: 'Creating…',
  tokenDays: 90,
  tokenCreated:
    'Copy this token now. PMM shows it only once, and it expires in 90 days.',
  accessControlOn:
    'Access control is on, so PMM refuses service-account tokens on Query Analytics and metrics. Connect with a PMM user’s credentials as Basic authentication instead; that user’s access roles then filter what the tools read.',
  clientsLabel: 'Client configuration',
  clientsCaption: 'Paste one of these into your AI client.',
  claudeCode: 'Claude Code',
  cursor: 'Cursor',
  curl: 'Any client (curl)',
  exfiltrationWarning:
    "Don't connect PMM to an AI client that also runs unattended tools able to send data out, such as web requests, email or file upload. Text from your databases can carry instructions that steer such a client.",
  docsLink: 'Read the MCP endpoint documentation',
  docsUrl:
    'https://docs.percona.com/percona-monitoring-and-management/3/api/mcp.html',
};
