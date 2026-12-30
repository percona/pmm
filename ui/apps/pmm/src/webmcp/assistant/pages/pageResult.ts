import { ASSISTANT_PAGES_PATH } from 'lib/constants';
import type { AssistantPage } from 'types/assistant.types';
import { z } from 'zod';

export const pagePath = (pageId: string) => `${ASSISTANT_PAGES_PATH}/${pageId}`;

// Names a page as it was read: the page tools change no other, and only as long as it is the same.
export const pageVersion = ({
  pageId,
  revision,
}: Pick<AssistantPage, 'pageId' | 'revision'>) =>
  `${pageId.slice(0, 8)}-${revision}`;

const resultSchema = z.object({
  page_id: z.string().regex(/^[\w-]+$/),
  title: z.string(),
});

// The page that a page tool made or changed, read from its output, which can come from a saved chat.
export const pageFromOutput = (output: unknown) => {
  const { data } = resultSchema.safeParse(output);
  return data && { ...data, path: pagePath(data.page_id) };
};
