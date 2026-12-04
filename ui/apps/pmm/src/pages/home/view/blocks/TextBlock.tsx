import { FC } from 'react';
import Markdown from 'react-markdown';
import Box from '@mui/material/Box';

export const TextBlock: FC<{ text: string }> = ({ text }) => (
  <Box sx={{ '& p': { m: 0, mb: 1 }, '& p:last-child': { mb: 0 } }}>
    <Markdown skipHtml>{text}</Markdown>
  </Box>
);
