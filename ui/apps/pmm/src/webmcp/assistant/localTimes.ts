import { tz } from '@date-fns/tz';
import { format } from 'date-fns';

export const RFC3339 =
  /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$/i;

// RFC 3339 in whole seconds with the offset of the time zone, such as 2026-12-30T22:31:00-03:00.
export const toLocalTime = (time: Date, timezone: string) =>
  format(time, "yyyy-MM-dd'T'HH:mm:ssxxx", { in: tz(timezone) });

const UTC_TIME =
  /(\\?["'`]|[?&][\w.-]+=)?(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z)(\\?["'`])?/g;

// Gives the UTC times in a tool's result in the user's time zone, so that the model never converts one itself. A time
// in a link, or in quotes inside a text, stays: it can be part of a query.
export const withLocalTimes = (result: string, timezone: string) =>
  result.replace(
    UTC_TIME,
    (match, before: string = '', time: string, after: string = '') => {
      const isJsonValue = before === '"' && after === '"';
      const date = new Date(time);
      return (before && !isJsonValue) || Number.isNaN(date.getTime())
        ? match
        : `${before}${toLocalTime(date, timezone)}${after}`;
    }
  );
