import Box from '@mui/material/Box';
import CssBaseline from '@mui/material/CssBaseline';
import GlobalStyles from '@mui/material/GlobalStyles';
import {
  createTheme,
  type SxProps,
  type Theme,
  ThemeProvider,
} from '@mui/material/styles';
import Typography from '@mui/material/Typography';
import { pmmThemeOptions } from '@percona/peak-ui';
import { useUser } from 'contexts/user';
import { useTimezone } from 'hooks/utils/useTimezone';
import type { FC, PropsWithChildren } from 'react';
import { formatFullTime } from '../blocks/blocks.utils';
import { Messages } from './export.messages';

// Fits A4 and Letter with the margins below.
const PAPER_WIDTH = 680;
const LIGHT_THEME = createTheme(pmmThemeOptions('light'));
const screenTheme = (theme: Theme) => theme;

const PAGE_STYLES = {
  '@page': { margin: '12mm' },
  '@media print': {
    'html, body': {
      minHeight: '0 !important',
      background: 'none !important',
    },
    // The navigation, the chat, messages and everything else outside of the printed part.
    'body *:not(:has([data-printable]), [data-printable], [data-printable] *)':
      { display: 'none !important' },
    // What is around the printed part takes no room, and cuts nothing off.
    'body *:has([data-printable])': {
      display: 'block !important',
      width: 'auto !important',
      maxWidth: 'none !important',
      height: 'auto !important',
      minHeight: '0 !important',
      margin: '0 !important',
      padding: '0 !important',
      overflow: 'visible !important',
    },
  },
};

const PRINTED_SX: SxProps = {
  '@media print': {
    mx: 'auto',
    // Bars and labels are backgrounds, which browsers leave out by default.
    printColorAdjust: 'exact',
    WebkitPrintColorAdjust: 'exact',
    '& :is(button, .MuiIconButton-root)': { display: 'none !important' },
    // Lists, queries and code show in full.
    '& *': {
      maxHeight: 'none !important',
      overflow: 'visible !important',
      WebkitLineClamp: 'none !important',
    },
    '& :is(pre, pre *, .MuiTypography-noWrap)': {
      whiteSpace: 'pre-wrap !important',
      overflowWrap: 'anywhere !important',
    },
    // A column gets the width of its longest word, but not of a query.
    '& table': { display: 'table !important', width: '100%' },
    '& :is(td, thead th)': { overflowWrap: 'break-word' },
    '& td code': { overflowWrap: 'anywhere' },
    '& :is(li, tr)': { breakInside: 'avoid' },
    '& :is(h1, h2, h3, h4, h5, h6)': { breakAfter: 'avoid' },
  },
};

interface PrintableProps extends PropsWithChildren {
  title: string;
  // Above the content on paper, such as its time range.
  details?: string;
  isPrinting: boolean;
}

// The part of a page that goes on paper: in light colors, as wide as the paper, and with a heading of its own.
export const Printable: FC<PrintableProps> = ({
  title,
  details,
  isPrinting,
  children,
}) => {
  const { user } = useUser();
  const timezone = useTimezone();

  return (
    <ThemeProvider theme={isPrinting ? LIGHT_THEME : screenTheme}>
      {/* The colors of the elements that have no component, such as code. */}
      {isPrinting && <CssBaseline />}
      <GlobalStyles styles={PAGE_STYLES} />
      <Box
        data-printable
        sx={{
          color: 'text.primary',
          ...(isPrinting && { width: PAPER_WIDTH }),
          ...PRINTED_SX,
        }}
      >
        {isPrinting && (
          <Box component="header" sx={{ mb: 2 }}>
            <Typography
              variant="h4"
              component="h1"
              sx={{ overflowWrap: 'anywhere' }}
            >
              {title}
            </Typography>
            {details && <Typography variant="body2">{details}</Typography>}
            <Typography variant="body2" color="text.secondary">
              {Messages.printedBy(
                user?.login ?? '',
                formatFullTime(new Date().toISOString(), timezone)
              )}
            </Typography>
          </Box>
        )}
        {children}
      </Box>
    </ThemeProvider>
  );
};
