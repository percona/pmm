import Box from '@mui/material/Box';
import type { ChatPartRendererMap } from '@mui/x-chat/headless';
import { BlockCard } from './blocks/BlockCard';
import type { BlockSnapshot } from './blocks/blocks.types';
import { SHOW_BLOCK_TOOL } from './blocks/showBlockTool';
import { ItemBoundary } from './ItemBoundary';
import { MarkdownText } from './MarkdownText';

// Only finished blocks show between the text; the steps after it list the tool calls and the reasoning.
export const partRenderers: ChatPartRendererMap = {
  text: ({ part: { text }, message }) =>
    message.role === 'user' ? text : <MarkdownText>{text}</MarkdownText>,
  tool: ({ part: { toolInvocation } }) =>
    toolInvocation.toolName === SHOW_BLOCK_TOOL && toolInvocation.output ? (
      // The bubble has no space of its own between a card and the text around it.
      <Box sx={{ mb: 1.5, '* + &': { mt: 1.5 } }}>
        <ItemBoundary>
          <BlockCard snapshot={toolInvocation.output as BlockSnapshot} />
        </ItemBoundary>
      </Box>
    ) : null,
  reasoning: () => null,
};
