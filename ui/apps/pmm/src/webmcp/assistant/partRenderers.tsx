import Box from '@mui/material/Box';
import type { ChatMessage, ChatPartRendererMap } from '@mui/x-chat/headless';
import { BlockCard } from './blocks/BlockCard';
import type { BlockSnapshot } from './blocks/blocks.types';
import { SHOW_BLOCK_TOOL } from './blocks/showBlockTool';
import { ItemBoundary } from './ItemBoundary';
import { MarkdownText } from './MarkdownText';
import { PageCard } from './pages/PageCard';
import { pageFromOutput } from './pages/pageResult';
import { isPageTool } from './pages/toolNames';

const pagesOf = ({ parts }: ChatMessage) =>
  parts.flatMap((part) => {
    if (part.type !== 'tool' || !isPageTool(part.toolInvocation.toolName)) {
      return [];
    }
    const page = pageFromOutput(part.toolInvocation.output);
    return page ? [{ ...page, callId: part.toolInvocation.toolCallId }] : [];
  });

// The page that a call made or changed, unless a later call of the answer changed it again.
const pageOfCall = (message: ChatMessage, toolCallId: string) => {
  const pages = pagesOf(message);
  const page = pages.find(({ callId }) => callId === toolCallId);
  const last = pages.filter(({ page_id }) => page_id === page?.page_id).at(-1);
  return page === last ? page : undefined;
};

// Only finished blocks and pages show between the text; the steps after it list the tool calls and the reasoning.
export const partRenderers: ChatPartRendererMap = {
  text: ({ part: { text }, message }) =>
    message.role === 'user' ? text : <MarkdownText>{text}</MarkdownText>,
  tool: ({ part: { toolInvocation }, message }) => {
    const page = pageOfCall(message, toolInvocation.toolCallId);
    const card =
      toolInvocation.toolName === SHOW_BLOCK_TOOL && toolInvocation.output ? (
        <BlockCard snapshot={toolInvocation.output as BlockSnapshot} />
      ) : (
        page && <PageCard title={page.title} path={page.path} />
      );
    return card ? (
      // The bubble has no space of its own between a card and the text around it.
      <Box sx={{ mb: 1.5, '* + &': { mt: 1.5 } }}>
        <ItemBoundary>{card}</ItemBoundary>
      </Box>
    ) : null;
  },
  reasoning: () => null,
};
