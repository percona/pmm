import { useQueryClient } from '@tanstack/react-query';
import { useStorePage } from 'hooks/api/useAssistant';
import { useMemo, useRef } from 'react';
import { useLocation } from 'react-router-dom';
import { describeView } from '../../uiState';
import { useOpenPath } from '../../useOpenPath';
import { pageBlockKey } from './loadPageBlock';
import { createPageTools } from './pageTools';
import { useOfferUndo } from './useOfferUndo';

// The page tools for this tab. They are stable, so navigation doesn't register them again.
export const usePageTools = (getConversationId?: () => string) => {
  const { pathname } = useLocation();
  const openPath = useOpenPath();
  const queryClient = useQueryClient();
  const storePage = useStorePage();
  const offerUndo = useOfferUndo();
  const current = useRef({ pathname, storePage, offerUndo });
  current.current = { pathname, storePage, offerUndo };

  return useMemo(
    () =>
      createPageTools({
        getOpenPageId: () =>
          describeView(current.current.pathname, '', '').assistant_page_id,
        getConversationId,
        openPath,
        storePage: (page) => current.current.storePage(page),
        storeBlock: (item, range, snapshot) =>
          queryClient.setQueryData(pageBlockKey(item, range), snapshot),
        onEdited: (previous, saved) =>
          current.current.offerUndo(previous, saved),
      }),
    [getConversationId, openPath, queryClient]
  );
};
