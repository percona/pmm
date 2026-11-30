import { describe, expect, it } from 'vitest';
import {
  buildMcpSnippets,
  getMcpEndpoint,
  newServiceAccountName,
} from './AiClients.utils';

describe('getMcpEndpoint', () => {
  it('uses the public address, adding https when it has no scheme', () => {
    expect(getMcpEndpoint('pmm.example.com', 'https://localhost')).toBe(
      'https://pmm.example.com/mcp'
    );
    expect(getMcpEndpoint('http://pmm.example.com/', 'https://localhost')).toBe(
      'http://pmm.example.com/mcp'
    );
  });

  it("falls back to the browser's origin", () => {
    expect(getMcpEndpoint('', 'https://localhost:5175')).toBe(
      'https://localhost:5175/mcp'
    );
    expect(getMcpEndpoint(undefined, 'https://pmm')).toBe('https://pmm/mcp');
  });
});

describe('buildMcpSnippets', () => {
  it('fills in a token', () => {
    const snippets = buildMcpSnippets('https://pmm/mcp', {
      kind: 'token',
      token: 'glsa_abc',
    });

    expect(snippets.claudeCode).toBe(
      'claude mcp add --transport http pmm https://pmm/mcp \\\n  --header "Authorization: Bearer glsa_abc"'
    );
    expect(JSON.parse(snippets.cursor)).toEqual({
      mcpServers: {
        pmm: {
          url: 'https://pmm/mcp',
          headers: { Authorization: 'Bearer glsa_abc' },
        },
      },
    });
    expect(snippets.curl).toContain('-H "Authorization: Bearer glsa_abc"');
    expect(snippets.curl).toContain('"name":"pmm_version"');
  });

  it('uses placeholders when no token exists, or for Basic credentials', () => {
    expect(
      buildMcpSnippets('https://pmm/mcp', { kind: 'placeholder-token' })
        .claudeCode
    ).toContain('Bearer <token>');
    expect(
      buildMcpSnippets('https://pmm/mcp', { kind: 'basic' }).claudeCode
    ).toContain('Basic <base64 of user:password>');
  });
});

describe('newServiceAccountName', () => {
  it('names the account after the time', () => {
    expect(newServiceAccountName(new Date('2026-11-27T22:35:01.123Z'))).toBe(
      'mcp-client-20261127223501'
    );
  });
});
