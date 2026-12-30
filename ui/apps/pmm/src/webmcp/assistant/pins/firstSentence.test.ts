import { describe, expect, it } from 'vitest';
import { firstSentence } from './firstSentence';

describe('firstSentence', () => {
  it.each([
    ['db1 is slow. It needs an index.', 'db1 is slow.'],
    ['No full stop here', 'No full stop here'],
    [
      '# Summary\n\n**db1.example.com** runs `v8.0.36` on [node 1](/graph/d/x). More.',
      'db1.example.com runs v8.0.36 on node 1.',
    ],
    ['## Only a heading\nThe text\ngoes on. More.', 'The text goes on.'],
    ['- first item\n- second item', 'first item'],
    ['1. first item\n2. second item', 'first item'],
    ['> Quoted text! More.', 'Quoted text!'],
    ['```sql\nSELECT 1.\n```\n\nThe query is fine.', 'The query is fine.'],
    ['| a | b |\n|---|---|\n\nAfter the table.', 'After the table.'],
    ['---\n\nAfter the line.', 'After the line.'],
    ['Reads max_connections often.', 'Reads max_connections often.'],
    ['<b>Not HTML</b>. More.', '<b>Not HTML</b>.'],
    ['# Only a heading', ''],
    ['```\nnever closed', ''],
    ['', ''],
  ])('of %j', (markdown, sentence) => {
    expect(firstSentence(markdown)).toBe(sentence);
  });

  it('cuts a long one', () => {
    const sentence = firstSentence(`${'long '.repeat(100)}end.`);

    expect(sentence.length).toBeLessThanOrEqual(160);
    expect(sentence).toMatch(/long…$/);
  });
});
