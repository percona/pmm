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

/**
 * Formatting helpers, on `date-fns` where `date-fns` has the answer.
 *
 * It is the monorepo's date library and `apps/pmm` already uses it, so parsing,
 * validity and differences come from there rather than from arithmetic kept here.
 *
 * `formatCompactDuration` is the exception, and deliberately not date-fns'
 * `formatCompactDuration`. Every caller is a table cell or a chip, where the string has to be
 * `2d 3h` rather than `2 days 3 hours`; date-fns emits words, and the short form needs
 * a custom `locale.formatDistance` - more code than the arithmetic it would replace. It
 * is named apart from date-fns' export of the same name so a file can import both.
 *
 * Absolute timestamps are not formatted here: they go through `@pmm-extensions/framework`'s
 * `formatTimestamp`, the format every PMM Extensions app shares.
 */

import { differenceInMilliseconds, isValid, parseISO } from 'date-fns';

/** Placeholder for a value that has no usable timestamp behind it. */
const NO_VALUE = '—';

/**
 * Parse a wire timestamp, or null when there is nothing usable.
 *
 * One place for the two failure modes every helper here shares: no value at all, and a
 * value that will not parse. `parseISO` answers an Invalid Date rather than throwing,
 * so `isValid` is what separates them.
 */
function parse(iso: string | null | undefined): Date | null {
  if (!iso) {
    return null;
  }
  const date = parseISO(iso);
  return isValid(date) ? date : null;
}

/**
 * Format a duration in seconds as a compact `2d 3h` / `4m 12s` string.
 *
 * Two units, never more: these land in table cells beside other numbers, and
 * `2d 3h 7m 12s` reads as noise where `2d 3h` reads at a glance.
 */
export function formatCompactDuration(
  seconds: number | null | undefined
): string {
  if (seconds == null || !Number.isFinite(seconds) || seconds < 0) {
    return '';
  }
  const rounded = Math.floor(seconds);
  if (rounded < 60) {
    return `${rounded}s`;
  }
  const units: [number, string][] = [
    [86400, 'd'],
    [3600, 'h'],
    [60, 'm'],
    [1, 's'],
  ];
  const parts: string[] = [];
  let left = rounded;
  for (const [size, suffix] of units) {
    const value = Math.floor(left / size);
    if (value > 0) {
      parts.push(`${value}${suffix}`);
      left -= value * size;
    }
    if (parts.length === 2) {
      break;
    }
  }
  return parts.join(' ');
}

/**
 * Age of a timestamp as `3m ago`, relative to `now`.
 *
 * Deliberately not `formatDistanceToNowStrict`: that rounds to a single unit and
 * answers "3 minutes ago", and these are columns where `1h 12m` and `1h 58m` have to
 * differ. The difference comes from date-fns; the rendering is the compact form above.
 *
 * `now` is injectable so tests do not depend on the clock.
 */
export function formatAge(
  iso: string | null | undefined,
  now: number = Date.now()
): string {
  const date = parse(iso);
  if (!date) {
    return NO_VALUE;
  }
  // Clamped rather than signed: a host whose clock runs ahead should read as "just
  // collected", not as a negative age.
  const seconds = Math.max(0, differenceInMilliseconds(now, date) / 1000);
  return `${formatCompactDuration(seconds) || '0s'} ago`;
}

/**
 * Wall-clock length of a run in seconds, or null while it is still going.
 *
 * Split out from formatRunDuration so a table can sort on the number: sorting the
 * formatted string puts "9s" after "10m".
 */
export function runDurationSeconds(
  startedAt: string,
  finishedAt: string | null | undefined
): number | null {
  const start = parse(startedAt);
  const end = parse(finishedAt);
  if (!start || !end) {
    return null;
  }
  const elapsed = differenceInMilliseconds(end, start);
  return elapsed < 0 ? null : elapsed / 1000;
}

/** Wall-clock length of a run; empty while it is still going. */
export function formatRunDuration(
  startedAt: string,
  finishedAt: string | null | undefined
): string {
  const seconds = runDurationSeconds(startedAt, finishedAt);
  if (seconds === null) {
    return '';
  }
  return formatCompactDuration(seconds) || '0s';
}

/**
 * Seconds a run has been going: to `finishedAt` once it has one, to `now` until then.
 *
 * The in-flight counterpart of {@link runDurationSeconds}, which stays null while a run
 * is still going because a table sorting on it should not see a number that moves.
 * Clamped at zero for the same reason as {@link formatAge}: a clock running behind the
 * server's should read as "just started", not as a negative time.
 */
export function runElapsedSeconds(
  startedAt: string,
  finishedAt: string | null | undefined,
  now: number = Date.now()
): number | null {
  const start = parse(startedAt);
  if (!start) {
    return null;
  }
  const end = parse(finishedAt);
  return Math.max(0, differenceInMilliseconds(end ?? now, start) / 1000);
}

/** {@link runElapsedSeconds}, formatted. Empty when the run has no start time. */
export function formatRunElapsed(
  startedAt: string,
  finishedAt: string | null | undefined,
  now: number = Date.now()
): string {
  const seconds = runElapsedSeconds(startedAt, finishedAt, now);
  if (seconds === null) {
    return '';
  }
  return formatCompactDuration(seconds) || '0s';
}

/** The noun for a count: `cluster` at 1, `clusters` otherwise (including 0). */
export function pluralize(
  count: number,
  singular: string,
  plural = `${singular}s`
): string {
  return count === 1 ? singular : plural;
}

/** `12.3%`: the plugin's one percentage format. */
export function formatPercent(percent: number, digits = 1): string {
  return `${percent.toFixed(digits)}%`;
}

const COMPACT_NUMBER = new Intl.NumberFormat('en', {
  notation: 'compact',
  maximumFractionDigits: 1,
});

/** `3.1K`, `650`, `1.2M`: rates and counts that only need their magnitude. */
export function formatCompactNumber(value: number): string {
  return COMPACT_NUMBER.format(value);
}

/** `3.1K/s`: a compact rate per second. */
export function formatRate(value: number): string {
  return `${formatCompactNumber(value)}/s`;
}

/** `52%`: a share from 0 to 1, as a whole percentage. */
export function formatShare(share: number): string {
  return formatPercent(share * 100, 0);
}

const oneDecimal = (value: number) => Number(value.toFixed(1));

/** `24 ms`, with a decimal below 10 ms so a fast operation doesn't read `0 ms`. */
export function formatMillis(ms: number): string {
  return `${ms < 10 ? oneDecimal(ms) : Math.round(ms)} ms`;
}

/** `20.5 h`, for a chart axis or tooltip. */
export function formatHours(hours: number): string {
  return `${oneDecimal(hours)} h`;
}

/** `1.5 s`, for a chart axis or tooltip. */
export function formatSeconds(seconds: number): string {
  return `${oneDecimal(seconds)} s`;
}

const BYTE_UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];

/** `61 GiB`, `1.6 TiB`: one decimal below 10, whole numbers above. */
export function formatBytes(bytes: number): string {
  let value = Math.max(0, bytes);
  let unit = 0;
  while (value >= 1024 && unit < BYTE_UNITS.length - 1) {
    value /= 1024;
    unit++;
  }
  const digits = value < 10 && unit > 0 ? 1 : 0;
  return `${value.toFixed(digits)} ${BYTE_UNITS[unit]}`;
}
