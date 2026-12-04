import { FC } from 'react';
import Markdown from 'react-markdown';
import Box from '@mui/material/Box';

export const TextBlock: FC<{ text: string }> = ({ text }) => (
  <Box sx={{ '& p': { m: 0, mb: 1 }, '& p:last-child': { mb: 0 } }}>
    {/* Images are dropped: they would load from any server as soon as the answer is shown. */}
    <Markdown skipHtml disallowedElements={['img']} unwrapDisallowed>
      {text}
    </Markdown>
  </Box>
);
