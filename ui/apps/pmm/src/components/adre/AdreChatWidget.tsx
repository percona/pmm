import {
  Box,
  Collapse,
  IconButton,
  Paper,
  Stack,
  TextField,
  ThemeProvider,
  Typography,
} from '@mui/material';
import { adreTheme } from './adreTheme';
import { adreColors } from './adreAnswerSx';
import ChatIcon from '@mui/icons-material/Chat';
import CloseIcon from '@mui/icons-material/Close';
import AddCommentOutlined from '@mui/icons-material/AddCommentOutlined';
import SendIcon from '@mui/icons-material/Send';
import StopRounded from '@mui/icons-material/StopRounded';
import ExpandLess from '@mui/icons-material/ExpandLess';
import ExpandMore from '@mui/icons-material/ExpandMore';
import ContentCopy from '@mui/icons-material/ContentCopy';
import Check from '@mui/icons-material/Check';
import {
  FC,
  useState,
  useCallback,
  useEffect,
  useRef,
  useMemo,
  memo,
} from 'react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import rehypeRaw from 'rehype-raw';
import { useLocation } from 'react-router-dom';
import {
  useAdreChat,
  formatTimestamp,
  type ProgressStep,
  type ChatMessage,
} from 'hooks/useAdreChat';
import { useGrafana } from 'contexts/grafana';
import { PanelScrollRootProvider } from 'components/adre/adre-chat-markdown';
import {
  getMarkdownComponents,
  remarkCodeMeta,
} from 'components/adre/adre-chat-markdown.helpers';
import { HolmesUsageFooter } from 'components/adre/HolmesUsageFooter';
import { AdreWorkingStatus } from 'components/adre/AdreWorkingStatus';
import { buildGrafanaDashboardContext } from 'components/adre/grafana-context';
import { showsAdreWidget } from './adreWidgetVisibility';

interface ChatMessageBubbleProps {
  msg: ChatMessage & { streaming?: boolean };
  idx: number;
  expandedReasoningIdx: number | null;
  setExpandedReasoningIdx: React.Dispatch<React.SetStateAction<number | null>>;
  expandedProgressIdx: number | null;
  setExpandedProgressIdx: React.Dispatch<React.SetStateAction<number | null>>;
  reasoning: string;
  response: string;
  loading: boolean;
  progressSteps: ProgressStep[];
  copiedMessageKey: string | null;
  onCopyMessage: (key: string, text: string) => void;
}

const ChatMessageBubble = memo<ChatMessageBubbleProps>(
  ({
    msg,
    idx,
    expandedReasoningIdx,
    setExpandedReasoningIdx,
    expandedProgressIdx,
    setExpandedProgressIdx,
    reasoning,
    response,
    loading,
    progressSteps,
    copiedMessageKey,
    onCopyMessage,
  }) => {
    const mdComponents = useMemo(
      () => getMarkdownComponents(msg.content || response || ''),
      [msg.content, response]
    );
    const messageKey = String(msg.serverMessageId ?? `row-${idx}`);
    const messageText = (msg.content || response || '').trim();

    return (
      <Box
        sx={{
          display: 'flex',
          justifyContent: msg.role === 'user' ? 'flex-end' : 'flex-start',
          alignSelf: msg.role === 'user' ? 'flex-end' : 'flex-start',
          maxWidth: '90%',
          minWidth: 0,
        }}
      >
        <Box
          sx={{
            // Without it a long code line widens the bubble past the panel, which clips it.
            minWidth: 0,
            px: 1.5,
            py: 1,
            borderRadius: 2,
            ...(msg.role === 'user'
              ? { bgcolor: '#2A2930', color: 'text.primary' }
              : {
                  bgcolor: adreColors.card,
                  border: 1,
                  borderColor: adreColors.border,
                }),
            '& img': { maxWidth: '100%', height: 'auto', display: 'block' },
            '& pre': { maxWidth: '100%', minWidth: 0 },
            fontSize: '0.85rem',
          }}
        >
          <Stack
            direction="row"
            justifyContent="space-between"
            alignItems="center"
            sx={{ mb: 0.25 }}
          >
            <Typography
              variant="caption"
              color="text.secondary"
              display="block"
              sx={{ fontSize: '0.65rem', opacity: 0.8 }}
            >
              {msg.role === 'user' ? 'You' : 'Assistant'}
              {msg.timestamp ? ` · ${formatTimestamp(msg.timestamp)}` : ''}
            </Typography>
            {msg.role === 'assistant' && messageText ? (
              <IconButton
                size="small"
                title={
                  copiedMessageKey === messageKey ? 'Copied' : 'Copy response'
                }
                onClick={() => onCopyMessage(messageKey, messageText)}
                sx={{
                  p: 0.25,
                  color:
                    copiedMessageKey === messageKey
                      ? 'success.light'
                      : 'text.secondary',
                }}
              >
                {copiedMessageKey === messageKey ? (
                  <Check fontSize="inherit" />
                ) : (
                  <ContentCopy fontSize="inherit" />
                )}
              </IconButton>
            ) : null}
          </Stack>
          {msg.role === 'user' ? (
            <Typography variant="body2" sx={{ whiteSpace: 'pre-wrap' }}>
              {msg.content}
            </Typography>
          ) : (
            <Box>
              {(msg.reasoning ?? (msg.streaming && reasoning)) && (
                <>
                  <IconButton
                    size="small"
                    onClick={() =>
                      setExpandedReasoningIdx((prev) =>
                        prev === idx ? null : idx
                      )
                    }
                    sx={{ p: 0, mr: 0.5 }}
                  >
                    {expandedReasoningIdx === idx ? (
                      <ExpandLess fontSize="small" />
                    ) : (
                      <ExpandMore fontSize="small" />
                    )}
                  </IconButton>
                  <Typography
                    component="span"
                    variant="caption"
                    color="text.secondary"
                    sx={{ cursor: 'pointer', fontSize: '0.75rem' }}
                    onClick={() =>
                      setExpandedReasoningIdx((prev) =>
                        prev === idx ? null : idx
                      )
                    }
                  >
                    Reasoning
                  </Typography>
                  <Collapse in={expandedReasoningIdx === idx}>
                    <Typography
                      variant="body2"
                      color="text.secondary"
                      sx={{
                        mt: 0.5,
                        fontStyle: 'italic',
                        whiteSpace: 'pre-wrap',
                        fontSize: '0.8rem',
                      }}
                    >
                      {msg.reasoning ?? reasoning}
                    </Typography>
                  </Collapse>
                  {(msg.content ?? response) && <Box sx={{ mt: 0.5 }} />}
                </>
              )}
              {msg.streaming && progressSteps.length > 0 && (
                <Box sx={{ mb: 0.5 }}>
                  <Typography
                    variant="caption"
                    color="text.secondary"
                    display="block"
                    sx={{ mb: 0.25, fontSize: '0.7rem' }}
                  >
                    Progress
                  </Typography>
                  <Stack component="ul" sx={{ m: 0, pl: 2, listStyle: 'none' }}>
                    {progressSteps.map((step: ProgressStep) => (
                      <Box
                        component="li"
                        key={step.id}
                        sx={{
                          display: 'flex',
                          alignItems: 'flex-start',
                          gap: 0.5,
                          py: 0.15,
                          fontSize: '0.75rem',
                          color:
                            step.status === 'done'
                              ? 'text.secondary'
                              : 'text.primary',
                        }}
                      >
                        <Typography
                          component="span"
                          variant="caption"
                          color="inherit"
                        >
                          {step.status === 'running' ? '⟳' : '✓'}{' '}
                          {step.toolName}
                        </Typography>
                      </Box>
                    ))}
                  </Stack>
                </Box>
              )}
              {!msg.streaming && (msg.progressSteps?.length ?? 0) > 0 && (
                <Box sx={{ mb: 0.5 }}>
                  <IconButton
                    size="small"
                    onClick={() =>
                      setExpandedProgressIdx((prev) =>
                        prev === idx ? null : idx
                      )
                    }
                    sx={{ p: 0, mr: 0.5 }}
                  >
                    {expandedProgressIdx === idx ? (
                      <ExpandLess fontSize="small" />
                    ) : (
                      <ExpandMore fontSize="small" />
                    )}
                  </IconButton>
                  <Typography
                    component="span"
                    variant="caption"
                    color="text.secondary"
                    sx={{ cursor: 'pointer', fontSize: '0.7rem' }}
                    onClick={() =>
                      setExpandedProgressIdx((prev) =>
                        prev === idx ? null : idx
                      )
                    }
                  >
                    Progress
                  </Typography>
                  <Collapse in={expandedProgressIdx === idx}>
                    <Stack
                      component="ul"
                      sx={{ m: 0, pl: 2, listStyle: 'none', mt: 0.25 }}
                    >
                      {(msg.progressSteps ?? []).map((step: ProgressStep) => (
                        <Box
                          component="li"
                          key={step.id}
                          sx={{
                            display: 'flex',
                            alignItems: 'flex-start',
                            gap: 0.5,
                            py: 0.15,
                            fontSize: '0.75rem',
                            color: 'text.secondary',
                          }}
                        >
                          <Typography
                            component="span"
                            variant="caption"
                            color="inherit"
                          >
                            ✓ {step.toolName}
                          </Typography>
                        </Box>
                      ))}
                    </Stack>
                  </Collapse>
                </Box>
              )}
              {(msg.content || response || '').trim() ? (
                <Markdown
                  remarkPlugins={[remarkGfm, remarkCodeMeta]}
                  rehypePlugins={[rehypeRaw]}
                  components={mdComponents}
                >
                  {msg.content || response}
                </Markdown>
              ) : msg.streaming && loading && !response ? (
                <AdreWorkingStatus
                  startedAt={msg.timestamp ?? Date.now()}
                  steps={progressSteps.length}
                />
              ) : null}
              {!msg.streaming && msg.role === 'assistant' && msg.usage ? (
                <HolmesUsageFooter usage={msg.usage} />
              ) : null}
            </Box>
          )}
        </Box>
      </Box>
    );
  }
);

const AdreChatWidgetContent: FC = () => {
  const {
    loading,
    progressSteps,
    allMessages,
    settings,
    response,
    reasoning,
    handleSend,
    stop,
    clearHistory,
    conversationId,
    conversations,
  } = useAdreChat();
  const location = useLocation();
  const { grafanaDocumentTitle } = useGrafana();
  const [open, setOpen] = useState(false);
  const [ask, setAsk] = useState('');
  const [expandedReasoningIdx, setExpandedReasoningIdx] = useState<
    number | null
  >(null);
  const [expandedProgressIdx, setExpandedProgressIdx] = useState<number | null>(
    null
  );
  const [copiedMessageKey, setCopiedMessageKey] = useState<string | null>(null);
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const [scrollRoot, setScrollRoot] = useState<HTMLElement | null>(null);
  const lastScrollRef = useRef(0);
  const copyResetTimerRef = useRef<number | null>(null);

  const isConfigured = settings?.enabled && !!settings?.url;
  // The widget continues the Assistant page's current conversation, so say which one it is.
  const conversationTitle =
    conversations.find((c) => c.id === conversationId)?.title ||
    'New conversation';
  const chatViaLabel = isConfigured ? conversationTitle : 'Not configured';

  const scrollToBottom = useCallback((instant?: boolean) => {
    const now = Date.now();
    if (!instant && now - lastScrollRef.current < 200) return;
    lastScrollRef.current = now;
    messagesEndRef.current?.scrollIntoView({
      behavior: instant ? 'auto' : 'smooth',
    });
  }, []);

  useEffect(() => {
    if (open) scrollToBottom(loading);
  }, [allMessages.length, response, reasoning, loading, open, scrollToBottom]);

  useEffect(() => {
    if (open) {
      const id = requestAnimationFrame(() => {
        messagesEndRef.current?.scrollIntoView({ behavior: 'auto' });
      });

      return () => cancelAnimationFrame(id);
    }
  }, [open]);

  useEffect(
    () => () => {
      if (copyResetTimerRef.current != null) {
        window.clearTimeout(copyResetTimerRef.current);
      }
    },
    []
  );

  const onCopyMessage = useCallback(async (key: string, text: string) => {
    if (!text.trim()) return;
    try {
      await navigator.clipboard.writeText(text);
      setCopiedMessageKey(key);
      if (copyResetTimerRef.current != null) {
        window.clearTimeout(copyResetTimerRef.current);
      }
      copyResetTimerRef.current = window.setTimeout(() => {
        setCopiedMessageKey((prev: string | null) =>
          prev === key ? null : prev
        );
      }, 1600);
    } catch {
      setCopiedMessageKey(null);
    }
  }, []);

  const onSend = useCallback(async () => {
    if (!ask.trim() || !isConfigured || loading) return;
    const userAsk = ask;
    setAsk('');
    const dashboardContext = buildGrafanaDashboardContext(
      location.pathname,
      location.search,
      window.location.origin,
      grafanaDocumentTitle
    );
    await handleSend(userAsk, {
      dashboardContext: dashboardContext || undefined,
    });
  }, [
    ask,
    isConfigured,
    loading,
    location.pathname,
    location.search,
    handleSend,
    grafanaDocumentTitle,
  ]);

  if (!isConfigured || !showsAdreWidget(location.pathname)) return null;

  return (
    <>
      <IconButton
        onClick={() => setOpen((o) => !o)}
        sx={{
          position: 'fixed',
          bottom: 24,
          right: 24,
          bgcolor: 'primary.main',
          color: 'primary.contrastText',
          width: 56,
          height: 56,
          boxShadow: 2,
          '&:hover': { bgcolor: 'primary.dark' },
          zIndex: 1300,
        }}
        aria-label="Open Assistant chat"
      >
        {open ? <CloseIcon /> : <ChatIcon />}
      </IconButton>
      {open && (
        <Paper
          elevation={8}
          sx={{
            position: 'fixed',
            bottom: 90,
            right: 24,
            width: 420,
            maxWidth: 'calc(100vw - 48px)',
            height: 520,
            display: 'flex',
            flexDirection: 'column',
            overflow: 'hidden',
            zIndex: 1300,
          }}
        >
          <Stack
            direction="row"
            alignItems="center"
            justifyContent="space-between"
            sx={{ p: 1, borderBottom: 1, borderColor: 'divider' }}
          >
            <Stack>
              <Typography variant="subtitle1">Assistant</Typography>
              <Typography variant="caption" color="text.secondary">
                {chatViaLabel}
              </Typography>
            </Stack>
            <Stack direction="row" gap={0.5}>
              <IconButton
                size="small"
                onClick={clearHistory}
                disabled={loading}
                title="New conversation"
                aria-label="New conversation"
              >
                <AddCommentOutlined fontSize="small" />
              </IconButton>
              <IconButton
                size="small"
                onClick={() => setOpen(false)}
                aria-label="Close Assistant chat"
              >
                <CloseIcon />
              </IconButton>
            </Stack>
          </Stack>
          <Box
            ref={(el) => setScrollRoot(el as HTMLElement | null)}
            sx={{
              flex: 1,
              overflow: 'auto',
              p: 1,
              bgcolor: adreColors.page,
              display: 'flex',
              flexDirection: 'column',
              gap: 1,
            }}
          >
            <PanelScrollRootProvider value={scrollRoot}>
              {allMessages.length === 0 ? (
                <Typography
                  color="text.secondary"
                  variant="body2"
                  sx={{ alignSelf: 'center', mt: 2 }}
                >
                  Ask a question about your database environment...
                </Typography>
              ) : (
                allMessages.map((msg, idx) => (
                  <ChatMessageBubble
                    key={`${msg.role}-${msg.timestamp ?? idx}`}
                    msg={msg}
                    idx={idx}
                    expandedReasoningIdx={expandedReasoningIdx}
                    setExpandedReasoningIdx={setExpandedReasoningIdx}
                    expandedProgressIdx={expandedProgressIdx}
                    setExpandedProgressIdx={setExpandedProgressIdx}
                    reasoning={reasoning}
                    response={response}
                    loading={loading}
                    progressSteps={progressSteps}
                    copiedMessageKey={copiedMessageKey}
                    onCopyMessage={onCopyMessage}
                  />
                ))
              )}
              <div ref={messagesEndRef} />
            </PanelScrollRootProvider>
          </Box>
          <Stack direction="row" gap={0.5} sx={{ p: 1 }}>
            <TextField
              size="small"
              placeholder="Message the Assistant..."
              value={ask}
              onChange={(e) => setAsk(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && !e.shiftKey && onSend()}
              fullWidth
              sx={{
                '& .MuiOutlinedInput-root': {
                  fontSize: '0.85rem',
                  bgcolor: adreColors.card,
                  '& fieldset': { borderColor: adreColors.border },
                },
              }}
            />
            {loading ? (
              <IconButton
                onClick={stop}
                aria-label="Stop"
                title="Stop the answer"
              >
                <StopRounded />
              </IconButton>
            ) : (
              <IconButton
                color="primary"
                onClick={onSend}
                disabled={!ask.trim()}
                aria-label="Send"
              >
                <SendIcon />
              </IconButton>
            )}
          </Stack>
        </Paper>
      )}
    </>
  );
};

/** AdreChatWidget in the Assistant's dark look. */
export const AdreChatWidget: FC = () => (
  <ThemeProvider theme={adreTheme}>
    <AdreChatWidgetContent />
  </ThemeProvider>
);
