/** Where a chart reads its times: `local` for the viewer's time zone, `utc`, or an IANA zone such as "Europe/Prague". */
export type ChartTimeZone = 'local' | 'utc' | (string & {});
