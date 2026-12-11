import { actionLabel, resultLabel, summarizeDetail } from './audit.utils';

describe('audit labels', () => {
  it('names known actions and keeps unknown codes', () => {
    expect(actionLabel('mcp.call')).toBe('Database tool call');
    expect(actionLabel('settings.content')).toBe('Content settings changed');
    expect(actionLabel('something.new')).toBe('something.new');
    expect(resultLabel('pending_approval')).toBe('Waiting for approval');
    expect(resultLabel('odd_state')).toBe('odd state');
  });
});

describe('summarizeDetail', () => {
  it('reads a tool call: who it was for, the SQL without its tag, the rows', () => {
    expect(
      summarizeDetail(
        JSON.stringify({
          acting_for: 'lucia@example.com',
          approval_id: 33,
          args: {
            database: 'shop',
            sql: "/* agent='a' */ UPDATE orders SET status = 'x'",
          },
          duration_ms: 3.2,
          trace_id: 'abc',
        })
      )
    ).toBe(
      "for lucia@example.com · UPDATE orders SET status = 'x' · request 33"
    );
  });

  it('lists the arguments of a tool without SQL', () => {
    expect(
      summarizeDetail(
        JSON.stringify({ args: { table: 'products', column: 'name' } })
      )
    ).toBe('table products · column name');
  });

  it('lists what a settings change set', () => {
    expect(
      summarizeDetail(
        JSON.stringify({
          store_content: false,
          masking_rules: 4,
          trace_id: 'x',
        })
      )
    ).toBe('store content: false · masking rules: 4');
  });

  it('keeps text that is not JSON', () => {
    expect(summarizeDetail('plain words')).toBe('plain words');
  });
});
