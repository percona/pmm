/**
 * Copyright (C) 2026 Percona LLC
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <https://www.gnu.org/licenses/>.
 */

import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { DbNameList, DbText } from '../src/components/DbText';
import { dbTextString } from '../src/dbText';

const hiddenOf = () =>
  screen.queryAllByTestId('om-hidden-character').map((el) => el.textContent);

describe('DbText', () => {
  it.each([
    ['a newline', 'a\nb', 'U+000A'],
    ['an escape', 'a\u001bb', 'U+001B'],
    ['a delete', 'a\u007fb', 'U+007F'],
    ['a C1 control', 'a\u0085b', 'U+0085'],
    ['a zero width space', 'a\u200bb', 'U+200B'],
    ['a right-to-left override', 'a\u202eb', 'U+202E'],
    ['an isolate', 'a\u2066b', 'U+2066'],
    ['a byte order mark', 'a\ufeffb', 'U+FEFF'],
    ['a soft hyphen', 'a\u00adb', 'U+00AD'],
    ['a vowel separator', 'a\u180eb', 'U+180E'],
    ['a filler', 'a\u3164b', 'U+3164'],
    ['the first tag', 'a\u{e0000}b', 'U+E0000'],
    ['the last tag', 'a\u{e007f}b', 'U+E007F'],
  ])('outlines %s', (_what, value, code) => {
    const { container } = render(<DbText value={value} name />);
    expect(hiddenOf()).toEqual([code]);
    expect(container).toHaveTextContent(`a${code}b`);
    expect(dbTextString(value)).toBe(`a[${code}]b`);
  });

  it('shows markup and other scripts as text', () => {
    const value = '<img src=x onerror=alert(1)> [a](b) żółć 数据 😀';
    const { container } = render(<DbText value={value} />);
    expect(container.textContent).toBe(value);
    expect(container.querySelector('img, a')).toBeNull();
    expect(hiddenOf()).toEqual([]);
  });

  it('does not outline a name that reads like a code', () => {
    render(<DbText value="U+000A" name />);
    expect(screen.getByText('U+000A')).toBeVisible();
    expect(hiddenOf()).toEqual([]);
  });
});

describe('DbNameList', () => {
  const names = Array.from({ length: 25 }, (_, i) => `db.c${i}`);

  it('shows twenty names until all are asked for', () => {
    render(<DbNameList names={names} />);
    expect(screen.getAllByRole('listitem')).toHaveLength(20);
    fireEvent.click(screen.getByRole('button', { name: 'Show all 25' }));
    expect(screen.getAllByRole('listitem')).toHaveLength(25);
    expect(screen.queryByText(/not listed/)).toBeNull();
  });

  it('says how many the server did not list', () => {
    render(<DbNameList names={names.slice(0, 3)} total={10} />);
    expect(screen.getByText('and 7 more not listed')).toBeVisible();
    expect(screen.queryByRole('button')).toBeNull();
  });
});
