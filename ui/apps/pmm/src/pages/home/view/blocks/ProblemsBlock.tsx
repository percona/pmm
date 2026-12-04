import { FC } from 'react';
import { useProblems } from 'hooks/api/useHome';
import { ProblemList } from '../../problems/ProblemList';
import { BlockFrame } from './BlockFrame';
import { BlockProps } from './blocks.types';

export const ProblemsBlock: FC<BlockProps> = ({
  block,
  shared,
  onEmptyChange,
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
      empty={problems.length === 0}
      shared={shared}
      onEmptyChange={onEmptyChange}
    >
      <ProblemList problems={problems} />
    </BlockFrame>
  );
};
