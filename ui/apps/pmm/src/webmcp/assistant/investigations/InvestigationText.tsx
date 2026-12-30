import Box from '@mui/material/Box';
import type { FC } from 'react';
import { MarkdownText } from '../MarkdownText';

// A text of an investigation, spaced as text of a page.
export const InvestigationText: FC<{ children: string }> = ({ children }) => (
  <Box
    sx={{
      typography: 'body1',
      overflowWrap: 'anywhere',
      '& :is(p, ul, ol)': { my: 1 },
      '& :is(ul, ol)': { pl: 3 },
      // The page has headings of its own above these.
      '& :is(h1, h2, h3, h4, h5, h6)': { typography: 'subtitle1', my: 1 },
      '& pre': { m: 0, p: 1, overflowX: 'auto' },
    }}
  >
    <MarkdownText>{children}</MarkdownText>
  </Box>
);
