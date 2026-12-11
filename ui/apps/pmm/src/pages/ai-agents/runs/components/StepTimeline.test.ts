import type { RunStep } from 'types/agentRuns.types';
import { isProtocolStep } from './StepTimeline';

const step = (label: string, attrs: Record<string, string> = {}) =>
  ({ label, attrs }) as RunStep;

describe('isProtocolStep', () => {
  it.each([
    'MCP send initialize',
    'MCP send tools/list',
    'MCP send notifications/initialized',
  ])('treats %s as MCP housekeeping', (label) => {
    expect(isProtocolStep(step(label))).toBe(true);
  });

  it('reads the MCP method attribute too', () => {
    expect(isProtocolStep(step('span', { 'mcp.method.name': 'ping' }))).toBe(
      true
    );
  });

  it('keeps tool calls and everything else', () => {
    expect(isProtocolStep(step('MCP send tools/call search_customer'))).toBe(
      false
    );
    expect(isProtocolStep(step('Model call: mac-agent'))).toBe(false);
  });
});
