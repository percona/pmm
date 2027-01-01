export const escapeRegExp = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

export const ptSummaryHostname = (hostname: string) =>
  new RegExp(`^\\s*Hostname \\| ${escapeRegExp(hostname)}$`, 'm');
