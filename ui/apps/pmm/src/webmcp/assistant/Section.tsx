import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import Typography from '@mui/material/Typography';
import { type FC, type PropsWithChildren, type ReactNode, useId } from 'react';

interface SectionProps extends PropsWithChildren {
  title: string;
  // Next to the title.
  action?: ReactNode;
}

// A titled part of the assistant's page and of an empty chat.
export const Section: FC<SectionProps> = ({ title, action, children }) => {
  const titleId = useId();
  return (
    <Box component="section" aria-labelledby={titleId}>
      <Stack
        direction="row"
        alignItems="center"
        justifyContent="space-between"
        sx={{ mb: 0.5 }}
      >
        <Typography id={titleId} variant="subtitle1" component="h3">
          {title}
        </Typography>
        {action}
      </Stack>
      {children}
    </Box>
  );
};
