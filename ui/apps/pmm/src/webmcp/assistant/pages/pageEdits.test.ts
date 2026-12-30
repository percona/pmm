import { expect, it } from 'vitest';
import {
  changeText,
  itemName,
  moveItem,
  removeItem,
  toggleWidth,
} from './pageEdits';
import { CONTENT } from './testPage';

const ids = ({ blocks }: typeof CONTENT) => blocks.map(({ id }) => id);

it('moves and removes a block', () => {
  expect(ids(moveItem(CONTENT, 'b1', 1))).toEqual(['b2', 'b1', 'b3']);
  expect(ids(moveItem(CONTENT, 'b3', -1))).toEqual(['b1', 'b3', 'b2']);
  expect(ids(removeItem(CONTENT, 'b2'))).toEqual(['b1', 'b3']);
});

it('switches between half and full width', () => {
  const { blocks } = toggleWidth(toggleWidth(CONTENT, 'b2'), 'b3');

  expect(blocks[1]).not.toHaveProperty('width');
  expect(blocks[2]).toMatchObject({ width: 'half' });
});

it('dates a text anew when it changes', () => {
  const [text] = changeText(CONTENT, 'b1', 'Fixed.').blocks;

  expect(text).toMatchObject({ id: 'b1', type: 'text', text: 'Fixed.' });
  expect(text.written_at).not.toBe(CONTENT.blocks[0].written_at);
});

it('names a text by its first line', () => {
  const text = { ...CONTENT.blocks[0], type: 'text' as const };
  const named = (value: string) =>
    itemName({ ...text, text: value } as (typeof CONTENT.blocks)[0]);

  expect(named('**db1** is slow.')).toBe('db1 is slow.');
  expect(named('## Summary\n\nMore')).toBe('Summary…');
  expect(named('x'.repeat(50))).toBe(`${'x'.repeat(40)}…`);
});
