import type { ChatMessage } from '@mui/x-chat/headless';
import { useQuery } from '@tanstack/react-query';
import { useId, useMemo, useState } from 'react';
import { useToolTitles } from '../steps/useToolTitles';
import { countAnswers, splitAtAnswer } from './answers';
import {
  evidenceForUpdate,
  evidenceFromMessages,
  type EvidenceItem,
  toEvidenceJson,
} from './evidence';
import { findPageBlocks, loadPageBlocks } from './pageEvidence';

// The evidence of an investigation that the chat updates.
interface SavedEvidence {
  items: EvidenceItem[];
  answers: number;
  unreadable: unknown[];
}

const NOTHING_SAVED: SavedEvidence = { items: [], answers: 0, unreadable: [] };

// The evidence that a chat has to choose from. The messages and what is saved must stay the same.
export const useEvidence = (
  messages: ChatMessage[],
  saved: SavedEvidence = NOTHING_SAVED
) => {
  const id = useId();
  const currentTitles = useToolTitles();
  const [titles] = useState(currentTitles);
  const [calls] = useState(() => findPageBlocks(messages));
  const [changed, setChanged] = useState<Set<EvidenceItem>>();
  const { data: pages, isLoading } = useQuery({
    queryKey: ['assistant:investigation-page-blocks', id],
    queryFn: ({ signal }) => loadPageBlocks(calls, signal),
    enabled: calls.length > 0,
    gcTime: 0,
    staleTime: Infinity,
  });
  const { items, chosen } = useMemo(() => {
    const [older, newer] = splitAtAnswer(messages, saved.answers).map((part) =>
      evidenceFromMessages(part, { titles, pageBlocks: pages?.blocks })
    );
    return evidenceForUpdate(saved.items, older, newer);
  }, [messages, saved, titles, pages]);
  const selected = changed ?? new Set(chosen);

  return {
    items,
    selected,
    select: setChanged,
    isLoading,
    missing: pages?.failed ?? 0,
    toJson: () =>
      toEvidenceJson(
        items.filter((item) => selected.has(item)),
        countAnswers(messages),
        saved.unreadable
      ),
  };
};
