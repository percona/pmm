import { FC } from 'react';
import Markdown from 'react-markdown';
import Box from '@mui/material/Box';
import { alpha } from '@mui/material/styles';
import { splitLead } from '../../home.utils';

interface TextBlockProps {
  text: string;
  lead?: boolean;
}

// Images are dropped: they would load from any server as soon as the answer is shown.
const Md: FC<{ text: string }> = ({ text }) => (
  <Markdown skipHtml disallowedElements={['img']} unwrapDisallowed>
    {text}
  </Markdown>
);

export const TextBlock: FC<TextBlockProps> = ({ text, lead }) => {
  const { lead: first, rest } = lead
    ? splitLead(text)
    : { lead: '', rest: text };

  return (
    <Box>
      {first && (
        <Box
          data-testid="text-lead"
          sx={(theme) => ({
            borderLeft: 3,
            borderColor: 'primary.main',
            bgcolor: alpha(theme.palette.primary.main, 0.08),
            borderRadius: 1,
            p: 1.5,
            mb: rest ? 1.5 : 0,
            '& p': { m: 0 },
          })}
        >
          <Md text={first} />
        </Box>
      )}
      {rest && (
        <Box
          sx={{
            color: 'text.secondary',
            '& p': { m: 0, mb: 1 },
            '& p:last-child': { mb: 0 },
            '& strong': { color: 'text.primary' },
          }}
        >
          <Md text={rest} />
        </Box>
      )}
    </Box>
  );
};
