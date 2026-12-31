import { describe, expect, it } from 'vitest';
import { isTicketUrlTemplate, ticketUrl } from './ticketUrl';

const TEMPLATE =
  'https://jira.example.com/create?pid=1&summary={title}&description={text}%0A{link}';
const LINK = 'https://pmm.example.com/pmm-ui/assistant/pages/p1';

const paramsOf = (url?: string) =>
  Object.fromEntries(new URL(url ?? '').searchParams);

describe('isTicketUrlTemplate', () => {
  it.each([
    TEMPLATE,
    'http://localhost:8080/{title}',
    'https://github.com/org/repo/issues/new?title={title}',
  ])('takes %s', (template) => {
    expect(isTicketUrlTemplate(template)).toBe(true);
  });

  it.each([
    ['another scheme', 'javascript:alert("{title}")'],
    ['an address without a scheme', 'jira.example.com/{title}'],
    ['a user name', 'https://admin@jira.example.com/{title}'],
    ['a password', 'https://:secret@jira.example.com/{title}'],
    ['a placeholder in the host', 'https://{link}.example.com/{title}'],
    ['a placeholder as the scheme', '{link}://jira.example.com/{title}'],
    ['no title', 'https://jira.example.com/{text}'],
    ['an empty address', ''],
  ])('refuses %s', (_, template) => {
    expect(isTicketUrlTemplate(template)).toBe(false);
  });
});

describe('ticketUrl', () => {
  it('keeps each value in its own parameter', () => {
    const ticket = {
      title: 'a&summary=b#c $& {text}',
      text: '# 100% of\n"orders" & más',
      link: LINK,
    };

    expect(paramsOf(ticketUrl(TEMPLATE, ticket))).toEqual({
      pid: '1',
      summary: ticket.title,
      description: `${ticket.text}\n${LINK}`,
    });
  });

  it('encodes a value once after a text with a question mark or an address', () => {
    const ticket = { title: 'a^b&c', text: '', link: LINK };

    for (const text of ['Why? a=', 'https://example.com/?', 'x=']) {
      const url = ticketUrl(
        `https://jira.example.com/create?uri=a?b=c&summary=${text}{title}`,
        ticket
      );
      expect(paramsOf(url).summary).toBe(`${text}a^b&c`);
    }
  });

  it('encodes a broken character instead of failing', () => {
    expect(
      ticketUrl('https://jira.example.com/{title}', {
        title: 'a\uD800b',
        text: '',
        link: LINK,
      })
    ).toBe('https://jira.example.com/a%EF%BF%BDb');
  });

  it('does not open another host or an address that is not a template', () => {
    const ticket = { title: '@evil.example', text: '', link: LINK };

    expect(
      ticketUrl('https://jira.example.com{title}', ticket)
    ).toBeUndefined();
    expect(ticketUrl('javascript:{title}', ticket)).toBeUndefined();
  });

  it.each([
    ['plain lines', 'SELECT 1'],
    // Each takes up to twelve characters in an address.
    ['lines that need encoding', '— ñ 数据库 😀'],
  ])('shortens %s at the end of a line', (_, line) => {
    const lines = Array.from({ length: 900 }, (_, i) => `${i} ${line}`);
    const url = ticketUrl(TEMPLATE, {
      title: 'Slow orders',
      text: lines.join('\n'),
      link: LINK,
    });

    expect(url?.length).toBeLessThanOrEqual(6000);
    // One more line would not have fit.
    expect(url?.length).toBeGreaterThan(5850);
    const { summary, description } = paramsOf(url);
    expect(summary).toBe('Slow orders');
    const [text, note] = description.split('\n\n');
    expect(note).toBe(`Shortened. The rest is at ${LINK}\n${LINK}`);
    expect(lines.slice(0, text.split('\n').length)).toEqual(text.split('\n'));
  });

  it('leaves out a single line that is too long', () => {
    expect(
      paramsOf(
        ticketUrl(TEMPLATE, {
          title: 'a',
          text: 'x'.repeat(9000),
          link: LINK,
        })
      ).description
    ).toBe(`Shortened. The rest is at ${LINK}\n${LINK}`);
  });

  it('gives no address when even the title is too long', () => {
    expect(
      ticketUrl(TEMPLATE, { title: '数'.repeat(900), text: 'a', link: LINK })
    ).toBeUndefined();
  });
});

describe('ticketUrl for ServiceNow', () => {
  const HOST = 'https://example.service-now.com';
  const QUERY = 'short_description={title}^description={text}';
  const ticket = {
    title: 'a&b=c#d%25 +^priority=1 {text}',
    text: '# 100% of\n"orders" & más^NQactive=true',
    link: LINK,
  };
  const fields = {
    short_description: 'a&b=c#d%25 + priority=1 {text}',
    description: '# 100% of\n"orders" & más NQactive=true',
  };

  // The fields that the form gets from the query in its own address.
  const fieldsOf = (formUrl: string) => {
    const { pathname, searchParams, hash } = new URL(formUrl, HOST);
    expect([pathname, searchParams.get('sys_id'), hash]).toEqual([
      '/incident.do',
      '-1',
      '',
    ]);
    expect([...searchParams.keys()]).toEqual(['sys_id', 'sysparm_query']);
    return Object.fromEntries(
      (searchParams.get('sysparm_query') ?? '').split('^').map((field) => {
        const equals = field.indexOf('=');
        return [field.slice(0, equals), field.slice(equals + 1)];
      })
    );
  };
  // What /nav_to.do opens.
  const innerUrl = (url?: string) => {
    const params = paramsOf(url);
    expect(Object.keys(params)).toEqual(['uri']);
    return params.uri;
  };

  it.each([
    ['as documented', `incident.do?sys_id=-1%26sysparm_query=${QUERY}`],
    [
      'encoded in full',
      `incident.do%3Fsys_id%3D-1%26sysparm_query%3Dshort_description%3D{title}%5Edescription%3D{text}`,
    ],
  ])('keeps each value in its field behind nav_to.do, %s', (_, uri) => {
    const url = ticketUrl(`${HOST}/nav_to.do?uri=${uri}`, ticket);

    expect(fieldsOf(innerUrl(url))).toEqual(fields);
  });

  it('keeps each value in its field of the form itself', () => {
    const url = ticketUrl(
      `${HOST}/incident.do?sys_id=-1&sysparm_query=${QUERY}`,
      ticket
    );

    expect(fieldsOf(url ?? '')).toEqual(fields);
  });

  it('gives ServiceNow no script to run', () => {
    const url = ticketUrl(
      `${HOST}/nav_to.do?uri=incident.do?sys_id=-1%26sysparm_query=${QUERY}`,
      { ...ticket, title: 'JavaScript:gs.log(1)' }
    );

    expect(fieldsOf(innerUrl(url)).short_description).toBe(
      'javascript :gs.log(1)'
    );
  });

  it('shortens a text by its length in the address', () => {
    const url = ticketUrl(
      `${HOST}/nav_to.do?uri=incident.do?sys_id=-1%26sysparm_query=${QUERY}`,
      { ...ticket, text: 'SELECT "a"\n'.repeat(900) }
    );

    expect(url?.length).toBeLessThanOrEqual(6000);
    expect(fieldsOf(innerUrl(url)).description).toMatch(
      /^SELECT "a"\n[^]*\n\nShortened\. The rest is at https:\/\/pmm\.example\.com/
    );
  });
});
