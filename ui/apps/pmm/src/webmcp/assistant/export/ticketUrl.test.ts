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
