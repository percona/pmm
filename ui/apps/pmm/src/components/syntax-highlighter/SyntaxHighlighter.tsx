import Box from '@mui/material/Box';
import Stack from '@mui/material/Stack';
import IconButton from '@mui/material/IconButton';
import ContentCopyIcon from '@mui/icons-material/ContentCopy';
import { useTheme } from '@mui/material/styles';
import { FC } from 'react';
import { PrismLight as ReactSyntaxHighlighter } from 'react-syntax-highlighter';
import { useCopyWithToast } from 'hooks/utils/useCopyWithToast';
import { getSyntaxHighlighterStyle } from './SyntaxHighlighter.utils';
import { Messages } from './SyntaxHighlighter.messages';

// Import only used languages to reduce bundle size
// @ts-ignore
import mongodb from 'react-syntax-highlighter/dist/esm/languages/prism/mongodb';
import json from 'react-syntax-highlighter/dist/esm/languages/prism/json';
import { SyntaxHighlighterProps } from './SyntaxHighlighter.types';

ReactSyntaxHighlighter.registerLanguage('mongodb', mongodb);
ReactSyntaxHighlighter.registerLanguage('json', json);

const SyntaxHighlighter: FC<SyntaxHighlighterProps> = ({
  language,
  content,
  showCopyButton = false,
  disableBorder = false,
  maxHeight,
  ...props
}) => {
  const theme = useTheme();
  const copyWithToast = useCopyWithToast();
  const highlighterStyle = getSyntaxHighlighterStyle(
    theme,
    language,
    showCopyButton
  );

  const handleCopy = async () => {
    await copyWithToast(content, Messages.copySuccess, Messages.copyFailed);
  };

  const highlighterBlock = (
    <>
      {/* @ts-ignore - react-syntax-highlighter types can be incompatible with the React version */}
      <ReactSyntaxHighlighter
        language={language}
        style={highlighterStyle}
        {...props}
      >
        {content}
      </ReactSyntaxHighlighter>
    </>
  );

  return (
    <Stack
      sx={{
        overflow: 'hidden',
        ...(!disableBorder && {
          borderWidth: 1,
          borderStyle: 'solid',
          borderColor: theme.palette.divider,
          borderRadius: Number(theme.shape.borderRadius) / 2,
        }),
        backgroundColor: theme.palette.surfaces?.high || 'transparent',
        position: 'relative',
      }}
    >
      {maxHeight != null ? (
        <Box sx={{ maxHeight, overflow: 'auto', minHeight: 0 }}>
          {highlighterBlock}
        </Box>
      ) : (
        highlighterBlock
      )}
      {showCopyButton && (
        <IconButton
          sx={{
            position: 'absolute',
            top: theme.spacing(1.5),
            right: theme.spacing(1.8),
            padding: 0,
          }}
          onClick={handleCopy}
        >
          <ContentCopyIcon sx={{ width: 18, height: 18 }} color="disabled" />
        </IconButton>
      )}
    </Stack>
  );
};

export default SyntaxHighlighter;
