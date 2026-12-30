import { AxiosError, type AxiosResponse } from 'axios';
import type { AssistantPage } from 'types/assistant.types';
import type { PageContent } from './pageContent';

export const WRITTEN_AT = '2026-12-30T12:00:00Z';

export const CONTENT: PageContent = {
  range: '1h',
  blocks: [
    { id: 'b1', type: 'text', text: 'db1 is slow.', written_at: WRITTEN_AT },
    { id: 'b2', type: 'stat', title: 'Uptime', query: 'up', width: 'half' },
    { id: 'b3', type: 'stat', title: 'Threads', query: 'threads' },
  ],
};

export const PAGE: AssistantPage = {
  pageId: 'p1',
  title: 'Overview',
  content: JSON.stringify(CONTENT),
  revision: 3,
  pinId: '',
  textsShareable: true,
  createdAt: WRITTEN_AT,
  updatedAt: WRITTEN_AT,
};

export const pageWith = (content: Partial<PageContent>): AssistantPage => ({
  ...PAGE,
  content: JSON.stringify({ ...CONTENT, ...content }),
});

export const failure = (status: number, message = 'refused') =>
  new AxiosError('failed', undefined, undefined, undefined, {
    status,
    data: { message },
  } as AxiosResponse);
