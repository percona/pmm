export type McpCredential =
  | { kind: 'token'; token: string }
  | { kind: 'placeholder-token' }
  | { kind: 'basic' };

export interface McpClientSnippets {
  claudeCode: string;
  cursor: string;
  curl: string;
}

// The address MCP clients use: the public address when set, otherwise the one this browser uses.
export const getMcpEndpoint = (
  publicAddress: string | undefined,
  origin: string
) => {
  let base = publicAddress?.trim() || origin;
  if (!base.includes('://')) {
    base = `https://${base}`;
  }
  return `${base.replace(/\/+$/, '')}/mcp`;
};

export const getAuthorizationHeader = (credential: McpCredential) => {
  switch (credential.kind) {
    case 'token':
      return `Bearer ${credential.token}`;
    case 'placeholder-token':
      return 'Bearer <token>';
    case 'basic':
      return 'Basic <base64 of user:password>';
  }
};

export const buildMcpSnippets = (
  endpoint: string,
  credential: McpCredential
): McpClientSnippets => {
  const header = getAuthorizationHeader(credential);

  return {
    claudeCode: `claude mcp add --transport http pmm ${endpoint} \\\n  --header "Authorization: ${header}"`,
    cursor: JSON.stringify(
      {
        mcpServers: {
          pmm: { url: endpoint, headers: { Authorization: header } },
        },
      },
      null,
      2
    ),
    curl: [
      `curl -X POST ${endpoint} \\`,
      `  -H "Authorization: ${header}" \\`,
      '  -H "Content-Type: application/json" \\',
      '  -H "Accept: application/json, text/event-stream" \\',
      `  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pmm_version","arguments":{}}}'`,
    ].join('\n'),
  };
};

// Grafana requires unique service-account names, so each new token gets its own account.
export const newServiceAccountName = (now: Date) =>
  `mcp-client-${now.toISOString().slice(0, 19).replace(/[-:T]/g, '')}`;
