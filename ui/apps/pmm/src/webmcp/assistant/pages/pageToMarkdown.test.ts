import { QueryClient } from '@tanstack/react-query';
import { expect, it } from 'vitest';
import { query, stat } from '../blocks/testSnapshots';
import { pageBlockKey } from './loadPageBlock';
import type { PageBlock, PageContent } from './pageContent';
import { pageToMarkdown } from './pageToMarkdown';

const UPTIME: PageBlock = { id: 'b1', type: 'stat', title: 'Up [x](y)' };
const QUERY: PageBlock = { id: 'b2', type: 'query', title: 'Slow query' };

const toMarkdown = (content: PageContent, queryClient: QueryClient) =>
  pageToMarkdown({
    title: '<b>Overview</b>',
    details: ['Last hour'],
    content,
    queryClient,
  });

it('has no HTML, links or images from the titles, texts and data', () => {
  const queryClient = new QueryClient();
  queryClient.setQueryData(pageBlockKey(QUERY, '1h'), query);

  const markdown = toMarkdown(
    {
      range: '1h',
      blocks: [
        {
          id: 'b0',
          type: 'text',
          text: 'See ![x](https://evil.example/a.png)',
          written_at: '2026-12-30T12:00:00Z',
        },
        QUERY,
        UPTIME,
      ],
    },
    queryClient
  );

  expect(markdown).toContain('# \\<b>Overview\\</b>\n\n- Last hour\n');
  expect(markdown).toContain('See x (`https://evil.example/a.png`)');
  // Outside of code, a backslash makes the character plain text.
  expect(markdown.replace(/`[^`]*`/g, '')).not.toMatch(/(?<!\\)[<[]/);
});

it('says why a block has no data, and leaves out its older data', async () => {
  const queryClient = new QueryClient();
  const queryKey = pageBlockKey(UPTIME, '1h');
  queryClient.setQueryData(queryKey, stat);
  await queryClient
    .fetchQuery({
      queryKey,
      retry: false,
      queryFn: () => Promise.reject(new Error('the server is down')),
    })
    .catch(() => undefined);

  const markdown = toMarkdown({ range: '1h', blocks: [UPTIME] }, queryClient);

  expect(markdown).toContain(
    '- **Up \\[x\\](y)**: PMM could not load this: the server is down'
  );
  expect(markdown).not.toContain('51.5');
});
