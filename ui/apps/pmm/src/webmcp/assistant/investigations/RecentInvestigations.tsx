import Button from '@mui/material/Button';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { useInvestigations } from 'hooks/api/useAssistant';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import type { FC } from 'react';
import { Link } from 'react-router-dom';
import { LoadError } from '../LoadError';
import { Section } from '../Section';
import { InvestigationList } from './InvestigationList';
import { Messages } from './investigations.messages';

// The investigations that changed last; the page of its own has them all.
export const RecentInvestigations: FC<{ max: number }> = ({ max }) => {
  const { data, error, refetch } = useInvestigations({ pageSize: max });

  const renderContent = () => {
    if (!data) {
      return error ? (
        <LoadError message={Messages.failed} onRetry={() => void refetch()} />
      ) : (
        <Skeleton
          variant="rounded"
          height={96}
          role="status"
          aria-label={Messages.loading}
        />
      );
    }
    if (data.investigations.length === 0) {
      return (
        <Typography variant="body2" color="text.secondary">
          {Messages.empty}
        </Typography>
      );
    }
    return (
      <>
        <InvestigationList investigations={data.investigations} />
        <Button size="small" component={Link} to={INVESTIGATIONS_PATH}>
          {Messages.showAll}
        </Button>
      </>
    );
  };

  return <Section title={Messages.title}>{renderContent()}</Section>;
};
