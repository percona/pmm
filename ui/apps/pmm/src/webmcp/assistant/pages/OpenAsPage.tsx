import ArticleOutlined from '@mui/icons-material/ArticleOutlined';
import Button from '@mui/material/Button';
import {
  chatSelectors,
  useChatStore,
  useMessageContentTabIndex,
  useMessageContext,
} from '@mui/x-chat/headless';
import { useCreatePage } from 'hooks/api/useAssistant';
import { enqueueSnackbar } from 'notistack';
import { type FC, useState } from 'react';
import { PathLink } from '../blocks/PathLink';
import { textOf } from '../history/modelHistory';
import { titleOf } from '../history/savedMessages';
import { useConversationId } from '../history/useConversationId';
import { useOpenPath } from '../../useOpenPath';
import { answerToPage, hasBlock } from './answerToPage';
import { MAX_PAGE_BLOCKS } from './pageContent';
import { pagePath } from './pageResult';
import { Messages } from './pages.messages';
import { saveError } from './saveError';

// Under an answer with blocks: keeps it as a page.
export const OpenAsPage: FC = () => {
  const { message, streaming } = useMessageContext();
  const store = useChatStore();
  const tabIndex = useMessageContentTabIndex();
  const openPath = useOpenPath();
  const conversationId = useConversationId();
  const [pageId, setPageId] = useState<string>();
  const { mutate: create, isPending } = useCreatePage();

  if (pageId) {
    return (
      <PathLink path={pagePath(pageId)} variant="caption" tabIndex={tabIndex}>
        {Messages.open}
      </PathLink>
    );
  }
  if (!message || message.role === 'user' || streaming || !hasBlock(message)) {
    return null;
  }

  const makePage = () => {
    const messages = chatSelectors.messages(store.state);
    const question = messages
      .slice(
        0,
        messages.findIndex(({ id }) => id === message.id)
      )
      .filter(({ role }) => role === 'user')
      .at(-1);
    const { content, isCut } = answerToPage(message);
    create(
      {
        title: (question && titleOf(textOf(question))) || Messages.untitled,
        content: JSON.stringify(content),
        conversationId,
      },
      {
        onSuccess: (page) => {
          setPageId(page.pageId);
          openPath(pagePath(page.pageId));
          if (isCut) {
            enqueueSnackbar(Messages.firstBlocks(MAX_PAGE_BLOCKS), {
              variant: 'info',
            });
          }
        },
        onError: (err) => enqueueSnackbar(saveError(err), { variant: 'error' }),
      }
    );
  };

  return (
    <Button
      size="small"
      startIcon={<ArticleOutlined />}
      loading={isPending}
      loadingPosition="start"
      tabIndex={tabIndex}
      onClick={makePage}
      sx={{ alignSelf: 'flex-start' }}
    >
      {Messages.openAsPage}
    </Button>
  );
};
