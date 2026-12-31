import type { QueryClient } from '@tanstack/react-query';
import type { BlockSnapshot } from '../blocks/blocks.types';
import { NoDataError } from '../blocks/loadBlock';
import { plain, toSafeMarkdown } from '../investigations/safeMarkdown';
import { blockLines } from '../investigations/toMarkdown';
import { pageBlockKey } from './loadPageBlock';
import { isPageText, type PageContent } from './pageContent';
import { itemName, type PageItem } from './pageEdits';
import { Messages } from './pages.messages';

interface PageMarkdownOptions {
  title: string;
  // Under the title, such as the time range.
  details: string[];
  content: PageContent;
  // The end of the period in RFC 3339; now by default.
  until?: string;
  // Has the data that the page shows.
  queryClient: QueryClient;
}

// A page to paste somewhere else, with the data that it shows.
export const pageToMarkdown = ({
  title,
  details,
  content: { range, blocks },
  until,
  queryClient,
}: PageMarkdownOptions) => {
  const toLines = (item: PageItem) => {
    if (isPageText(item)) {
      return [item.text, '', `(${Messages.written(item.written_at)})`];
    }
    const { data, error } =
      queryClient.getQueryState<BlockSnapshot>(
        pageBlockKey(item, range, until)
      ) ?? {};
    // As on the page: older data would pass for the data of now.
    if (data && !error) {
      return blockLines(data);
    }
    const reason =
      !error || error instanceof NoDataError
        ? Messages.noData
        : Messages.blockFailed(error.message);
    return [`- **${plain(itemName(item))}**: ${plain(reason)}`];
  };

  return toSafeMarkdown(
    [
      `# ${plain(title)}`,
      '',
      ...details.map((detail) => `- ${plain(detail)}`),
      ...blocks.flatMap((item) => ['', ...toLines(item)]),
      '',
    ].join('\n')
  );
};
