import { expect, it } from 'vitest';
import { toSafeMarkdown } from './safeMarkdown';

const HERE = `${location.origin}/graph/d/mysql`;

it.each([
  [
    'an image',
    '![a chart](https://evil.example/a.png)',
    'a chart (`https://evil.example/a.png`)',
  ],
  [
    'an image by reference',
    '![a][x]\n\n[x]: https://evil.example/a.png',
    'a (`https://evil.example/a.png`)\n\n',
  ],
  ['an image of this PMM', `![a](${HERE})`, `a (\`${HERE}\`)`],
  [
    'an image in a link',
    '[![a](https://evil.example/a.png)](https://evil.example)',
    'a (`https://evil.example/a.png`) (`https://evil.example`)',
  ],
  [
    'an outside link',
    'See [**the** docs](https://evil.example).',
    'See **the** docs (`https://evil.example`).',
  ],
  [
    'an outside link by reference',
    '[docs][x]\n\n[x]: https://evil.example',
    'docs (`https://evil.example`)\n\n',
  ],
  [
    'an outside link with the path of PMM',
    '[docs](https://evil.example/graph/d/a)',
    'docs (`https://evil.example/graph/d/a`)',
  ],
  ['a script', '[a](javascript:alert(1))', 'a (`javascript:alert(1)`)'],
  [
    'a bare address',
    'Go to https://evil.example/a now',
    'Go to `https://evil.example/a` now',
  ],
  [
    'an address in brackets',
    '<https://evil.example>',
    '`https://evil.example`',
  ],
  ['a mail address', 'Ask dba@evil.example', 'Ask `dba@evil.example`'],
  [
    'HTML',
    'A <img src="https://evil.example/a.png"> B',
    'A `<img src="https://evil.example/a.png">` B',
  ],
  ['an HTML block', '<div>\n<img src=x>\n</div>', '`<div> <img src=x> </div>`'],
])('makes %s plain text', (_name, markdown, expected) => {
  expect(toSafeMarkdown(markdown)).toBe(expected);
});

it.each([
  ['a link to this PMM', `[the dashboard](${HERE}) and [QAN](/graph/d/qan)`],
  [
    'code',
    '`![a](https://evil.example)`\n\n```sql\nSELECT "<b>" -- https://evil.example\n```',
  ],
  ['the rest', '# A\n\n- **b** `c`\n\n| a | b |\n| - | - |\n| 1 | 2 < 3 |\n'],
])('keeps %s', (_name, markdown) => {
  expect(toSafeMarkdown(markdown)).toBe(markdown);
});

// The address is no link of its own until the bracket turns out to be text.
it('makes it all code when a link has no place in the text', () => {
  expect(toSafeMarkdown('[https://evil.example/a')).toBe(
    '```\n[https://evil.example/a\n```\n'
  );
});
