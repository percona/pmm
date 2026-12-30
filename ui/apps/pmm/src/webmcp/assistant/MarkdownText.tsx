import Box from '@mui/material/Box';
import { ChatCodeBlock } from '@mui/x-chat';
import { useMessageContentTabIndex } from '@mui/x-chat/headless';
import { GRAFANA_SUB_PATH, PMM_BASE_PATH } from 'lib/constants';
import { type FC, isValidElement, memo, type PropsWithChildren } from 'react';
import Markdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { toRouterPath } from '../uiState';
import { PathLink } from './blocks/PathLink';

// The time to parse grows faster than the text.
const MAX_LENGTH = 50_000;
// The end of an answer that is still being written. The addresses of PMM pages are long, so only the label shows.
const UNFINISHED_LINK = /\[([^\]\n]*)\]\([^)\n]*$/;

const isUnder = (path: string, base: string) =>
  path === base || path.startsWith(`${base}/`);

// The page of this PMM that a link leads to, or null. PMM's public address can differ from the one of this tab,
// so a link with another host counts when its path is one of PMM's; it opens here all the same.
const pmmPath = (href: string) => {
  if (!href || href.startsWith('#') || !URL.canParse(href, location.origin)) {
    return null;
  }
  const { host, pathname } = new URL(href, location.origin);
  return host === location.host ||
    isUnder(pathname, GRAFANA_SUB_PATH) ||
    isUnder(pathname, PMM_BASE_PATH)
    ? toRouterPath(href)
    : null;
};

const MarkdownLink: FC<PropsWithChildren<{ href?: string }>> = ({
  href = '',
  children,
}) => {
  const tabIndex = useMessageContentTabIndex();
  const path = pmmPath(href);
  if (path) {
    return (
      <PathLink path={path} tabIndex={tabIndex}>
        {children}
      </PathLink>
    );
  }
  // The address shows, because the text of a link can claim another one.
  return (
    <>
      {children}
      {/^https?:/i.test(href) && children !== href && ` (${href})`}
    </>
  );
};

const components: Components = {
  a: ({ href, children }) => (
    <MarkdownLink href={href}>{children}</MarkdownLink>
  ),
  // Loading an image from an address in the text would send that address out of PMM.
  img: ({ alt }) => alt,
  pre: ({ children }) => {
    const { className, children: code } = isValidElement<
      PropsWithChildren<{ className?: string }>
    >(children)
      ? children.props
      : {};
    return (
      <ChatCodeBlock language={/language-(\S+)/.exec(className ?? '')?.[1]}>
        {String(code ?? '').trimEnd()}
      </ChatCodeBlock>
    );
  },
};

// Markdown from a model or another user: raw HTML shows as text, no images, and links only to pages of this PMM.
export const MarkdownText: FC<{ children: string }> = memo(({ children }) => (
  <Box
    sx={{
      minWidth: 0,
      '& > * + p, & > p + *': { mt: 1 },
      // The chat bubble and the theme's inline code split words in narrow columns; a wide table scrolls instead.
      '& table': {
        display: 'block',
        overflowX: 'auto',
        my: 1,
        borderCollapse: 'collapse',
        wordBreak: 'normal',
      },
      '& :is(th, td)': {
        px: 1,
        py: 0.5,
        border: 1,
        borderColor: 'divider',
        textAlign: 'start',
        verticalAlign: 'top',
      },
      '& :is(th, td) code': { wordBreak: 'normal', whiteSpace: 'normal' },
      // Query text gets a readable line length instead of one word per line.
      '& td:has(code)': { minWidth: 180 },
    }}
  >
    {children.length > MAX_LENGTH ? (
      children
    ) : (
      <Markdown remarkPlugins={[remarkGfm]} components={components}>
        {children.replace(UNFINISHED_LINK, '$1')}
      </Markdown>
    )}
  </Box>
));
MarkdownText.displayName = 'MarkdownText';
