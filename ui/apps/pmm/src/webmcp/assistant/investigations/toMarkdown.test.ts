import { expect, it } from 'vitest';
import { query, stat, topQueries } from '../blocks/testSnapshots';
import { INVESTIGATION } from './testInvestigation';
import { toMarkdown } from './toMarkdown';

it('writes the texts, then the evidence as lines', () => {
  const markdown = toMarkdown(INVESTIGATION, [
    { type: 'block', snapshot: stat },
    {
      type: 'step',
      label: 'Looked up the top queries of db1',
      state: 'done',
      code: 'SELECT `a`\nFROM t',
      period: { from: 'now-6h', to: 'now' },
      input: 'INPUT',
      output: 'OUTPUT',
    },
  ]);

  expect(markdown).toContain(`# Slow orders on db1

- Status: Open
- Services: db1
- Drafted with PMM Assistant, saved by admin
- Updated: 2026-12-30T14:10:00Z

## Summary

The join takes **2.3 s**.

## Root cause

No index on \`orders.customer_id\`.

## Fix

\`\`\`sql
ALTER TABLE orders ADD INDEX (customer_id);
\`\`\`

## Evidence

- **The title** (2026-12-30T08:05:00.000Z to 2026-12-30T14:05:00.000Z)
`);
  expect(markdown).toContain(
    '- Looked up the top queries of db1: `` SELECT `a` FROM t `` (now-6h to now)\n'
  );
  expect(markdown).not.toMatch(/INPUT|OUTPUT/);
});

it('writes the timeline and the confidence as plain text', () => {
  const markdown = toMarkdown(
    {
      ...INVESTIGATION,
      timeline: [
        { time: '2026-12-30T13:00:00Z', text: 'It got slow.' },
        { time: '2026-12-30T14:00:00Z', text: '![x](y) <b>' },
      ],
      confidence: 'medium',
      confidenceReason: 'It fits <the> plan.',
    },
    []
  );

  expect(markdown).toContain(`The join takes **2.3 s**.

## Timeline

- 2026-12-30T13:00:00Z: It got slow.
- 2026-12-30T14:00:00Z: !\\[x\\](y) \\<b>

## Root cause

No index on \`orders.customer_id\`.

**Confidence: Medium.** It fits \\<the> plan.

## Fix
`);
});

it.each([
  ['', '- Ticket: INC\\[1\\]\n'],
  [
    'https://tickets.example.com/1',
    '- Ticket: INC\\[1\\] (`https://tickets.example.com/1`)\n',
  ],
])('writes the ticket, address "%s"', (ticketUrl, line) => {
  expect(
    toMarkdown({ ...INVESTIGATION, ticketId: 'INC[1]', ticketUrl }, [])
  ).toContain(`- Services: db1\n${line}- Drafted`);
});

it('leaves out empty texts', () => {
  const markdown = toMarkdown(
    { ...INVESTIGATION, rootCause: '', fix: '', serviceNames: [] },
    []
  );

  expect(markdown).not.toMatch(
    /Timeline|Root cause|Confidence|Fix|Evidence|Services|Ticket/
  );
});

it('has no HTML, links or images from names and query texts', () => {
  const markdown = toMarkdown(
    {
      ...INVESTIGATION,
      title: '![x](https://evil.example) <img src=x>',
      serviceNames: ['<b>db1</b>'],
    },
    [
      { type: 'block', snapshot: { ...topQueries, title: '[a](b)' } },
      { type: 'block', snapshot: query },
    ]
  );

  // Outside of code, a backslash makes the character plain text.
  expect(markdown.replace(/`[^`]*`/g, '')).not.toMatch(/(?<!\\)[<[]/);
  expect(markdown).toContain(
    '# !\\[x\\](`https://evil.example`) \\<img src=x>'
  );
});

it('has no images, HTML or outside links from the texts', () => {
  const markdown = toMarkdown(
    {
      ...INVESTIGATION,
      summary: '```',
      rootCause: '```\n![chart](https://evil.example/a.png)\n```',
      fix: '```\nSee https://evil.example/b',
    },
    []
  );

  expect(markdown).toContain('chart (`https://evil.example/a.png`)');
  expect(markdown).toContain('See `https://evil.example/b`');
});
