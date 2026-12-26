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

/** Characters that change or hide what a name looks like, as inclusive code point ranges. */
const HIDDEN: readonly (readonly [number, number])[] = [
  [0x00, 0x1f],
  [0x7f, 0x9f],
  [0xad, 0xad],
  [0x61c, 0x61c],
  [0x180e, 0x180e],
  [0x200b, 0x200f],
  [0x2028, 0x202e],
  [0x2060, 0x2069],
  [0x3164, 0x3164],
  [0xfeff, 0xfeff],
  [0xe0000, 0xe007f],
];

const isHidden = (codePoint: number): boolean =>
  HIDDEN.some(([from, to]) => codePoint >= from && codePoint <= to);

/** A stretch of a name: text as it is, or the code of one character that would not show. */
export interface DbTextPart {
  text: string;
  hidden: boolean;
}

/** Splits text that holds names from a database into what shows and what does not. */
export function dbTextParts(value: string): DbTextPart[] {
  const parts: DbTextPart[] = [];
  for (const character of value) {
    const codePoint = character.codePointAt(0) ?? 0;
    const last = parts[parts.length - 1];
    if (isHidden(codePoint)) {
      parts.push({
        text: `U+${codePoint.toString(16).toUpperCase().padStart(4, '0')}`,
        hidden: true,
      });
    } else if (last && !last.hidden) {
      last.text += character;
    } else {
      parts.push({ text: character, hidden: false });
    }
  }
  return parts;
}

/** The same as one string, for a tooltip or a label, with each hidden character's code in brackets. */
export const dbTextString = (value: string): string =>
  dbTextParts(value)
    .map(({ text, hidden }) => (hidden ? `[${text}]` : text))
    .join('');
