import { FC } from 'react';
import { useProblems } from 'hooks/api/useHome';
import { ProblemList } from '../../problems/ProblemList';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

export const ProblemsBlock: FC<BlockProps> = ({
  block,
  shared,
  onEmptyChange,
  onAsk,
}) => {
  const { data, isLoading, error } = useProblems();
  const problems = (data?.problems ?? []).filter(
    (p) => !block.serviceName || p.service === block.serviceName
  );

  return (
    <BlockFrame
      id={block.id}
      title={block.title}
      loading={isLoading}
      error={error}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      <ProblemList problems={problems} onAsk={onAsk} />
    </BlockFrame>
  );
};
