import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Typography from '@mui/material/Typography';
import { type FC, type PropsWithChildren, type ReactNode, useRef } from 'react';
import { flushSync } from 'react-dom';
import { Messages } from './investigations.messages';

interface ComparedProps extends PropsWithChildren {
  label: string;
  // What is saved now, when the field has something else.
  saved?: ReactNode;
  // Needs the whole width, so what is saved goes under it.
  isWide?: boolean;
  onKeep: () => void;
}

// A field, next to what is saved now if saving would change it.
export const Compared: FC<ComparedProps> = ({
  label,
  saved,
  isWide,
  onKeep,
  children,
}) => {
  const fieldRef = useRef<HTMLDivElement>(null);

  const keep = () => {
    flushSync(onKeep);
    // The button is gone, so the focus goes to the field.
    fieldRef.current
      ?.querySelector<HTMLElement>('input, textarea, button, [role="combobox"]')
      ?.focus();
  };

  return (
    <Box
      sx={{
        display: 'grid',
        gap: 1,
        alignItems: 'start',
        gridTemplateColumns:
          saved === undefined || isWide
            ? 'minmax(0, 1fr)'
            : { xs: 'minmax(0, 1fr)', md: 'repeat(2, minmax(0, 1fr))' },
      }}
    >
      <Box ref={fieldRef}>{children}</Box>
      {saved !== undefined && (
        <Box sx={{ border: 1, borderColor: 'divider', borderRadius: 1, p: 1 }}>
          <Typography
            variant="caption"
            component="p"
            color="text.secondary"
            sx={{ mb: 0.5 }}
          >
            {Messages.savedNow}
          </Typography>
          <Box
            role="group"
            aria-label={Messages.savedNowOf(label)}
            // Can scroll, so the keyboard has to reach it.
            tabIndex={0}
            sx={{
              typography: 'body2',
              maxHeight: 240,
              overflowY: 'auto',
              overflowWrap: 'anywhere',
              whiteSpace: 'pre-wrap',
            }}
          >
            {saved || Messages.nothingSaved}
          </Box>
          <Button
            size="small"
            aria-label={Messages.keepSavedOf(label)}
            onClick={keep}
          >
            {Messages.keepSaved}
          </Button>
        </Box>
      )}
    </Box>
  );
};
