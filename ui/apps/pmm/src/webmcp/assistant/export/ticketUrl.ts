import { Messages } from './export.messages';

// Longer addresses fail in some browsers and servers.
const MAX_URL = 6000;
const PLACEHOLDER = /\{(title|text|link)\}/g;

export const parseHttpUrl = (value: string) => {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' || url.protocol === 'http:' ? url : null;
  } catch {
    return null;
  }
};

// The rules of PMM Server: managed/models/assistant_settings_helpers.go.
export const isTicketUrlTemplate = (value: string) => {
  const url = parseHttpUrl(value);
  return (
    !!url &&
    !url.username &&
    !url.password &&
    !/[{}]/.test(url.host) &&
    value.includes('{title}')
  );
};

interface Ticket {
  title: string;
  text: string;
  link: string;
}

// Half of a character pair can't be encoded.
const encode = (value: string) =>
  encodeURIComponent(value.replace(/\p{Surrogate}/gu, '\uFFFD'));

// ServiceNow: "^" starts the next field, and a field that starts with "javascript:" is run.
const toQueryValue = (value: string) =>
  value.replace(/\^/g, ' ').replace(/javascript:/gi, 'javascript :');

// Whether what follows is in a parameter that holds an address with parameters of its own, as in /nav_to.do?uri=incident.do?sys_id=-1.
const isInInnerAddress = (start: string) => {
  const params = [...(parseHttpUrl(start)?.searchParams.values() ?? [])];
  return /^[^\s?]+\?[^\s=]+=/.test(params.at(-1) ?? '');
};

const fill = (template: string, ticket: Ticket) =>
  template.replace(PLACEHOLDER, (_, name: keyof Ticket, offset: number) => {
    const value = encode(
      template.includes('sysparm_query')
        ? toQueryValue(ticket[name])
        : ticket[name]
    );
    return isInInnerAddress(template.slice(0, offset))
      ? encodeURIComponent(value)
      : value;
  });

// Leaves out lines at the end of the text until the address is short enough.
const fillShortened = (template: string, ticket: Ticket) => {
  const { text, link } = ticket;
  const url = fill(template, ticket);
  if (url.length <= MAX_URL) {
    return url;
  }
  // Encoding makes no text shorter, so more than this never fits.
  const lines = text.slice(0, MAX_URL).split('\n');
  while (lines.length > 0) {
    lines.pop();
    const start = lines.join('\n').trimEnd();
    const shortened = fill(template, {
      ...ticket,
      text: `${start}${start && '\n\n'}${Messages.shortened(link)}`,
    });
    if (shortened.length <= MAX_URL) {
      return shortened;
    }
  }
  return undefined;
};

// The address of the form for a new ticket, or undefined when the template gives none that is safe to open.
export const ticketUrl = (template: string, ticket: Ticket) => {
  if (!isTicketUrlTemplate(template)) {
    return undefined;
  }
  const url = fillShortened(template, ticket);
  return url && parseHttpUrl(url)?.host === parseHttpUrl(template)?.host
    ? url
    : undefined;
};
