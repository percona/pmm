import Button from '@mui/material/Button';
import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Skeleton from '@mui/material/Skeleton';
import Typography from '@mui/material/Typography';
import { useInvestigations } from 'hooks/api/useAssistant';
import { useTimezone } from 'hooks/utils/useTimezone';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import type { FC } from 'react';
import { Link } from 'react-router-dom';
import { formatTime } from '../blocks/blocks.utils';
import { LoadError } from '../LoadError';
import { Section } from '../Section';
import { Messages } from './investigations.messages';

// The investigations that changed last; the page of its own has them all.
export const RecentInvestigations: FC<{ max: number }> = ({ max }) => {
  const timezone = useTimezone();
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
        <List dense disablePadding>
          {data.investigations.map(
            ({
              investigationId,
              title,
              status,
              serviceNames,
              author,
              updatedAt,
            }) => (
              <ListItem key={investigationId} disablePadding>
                <ListItemButton
                  component={Link}
                  to={`${INVESTIGATIONS_PATH}/${investigationId}`}
                >
                  <ListItemText
                    primary={title}
                    secondary={[
                      Messages.statuses[status],
                      serviceNames.join(', '),
                      author,
                      formatTime(updatedAt, timezone, new Date()),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                    slotProps={{
                      primary: { noWrap: true, title },
                      secondary: { noWrap: true },
                    }}
                    sx={{ my: 0 }}
                  />
                </ListItemButton>
              </ListItem>
            )
          )}
        </List>
        <Button size="small" component={Link} to={INVESTIGATIONS_PATH}>
          {Messages.showAll}
        </Button>
      </>
    );
  };

  return <Section title={Messages.title}>{renderContent()}</Section>;
};
