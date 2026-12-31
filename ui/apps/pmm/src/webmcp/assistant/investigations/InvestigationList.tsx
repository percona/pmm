import List from '@mui/material/List';
import ListItem from '@mui/material/ListItem';
import ListItemButton from '@mui/material/ListItemButton';
import ListItemText from '@mui/material/ListItemText';
import Typography from '@mui/material/Typography';
import { useTimezone } from 'hooks/utils/useTimezone';
import { INVESTIGATIONS_PATH } from 'lib/constants';
import type { FC } from 'react';
import { Link } from 'react-router-dom';
import type { Investigation } from 'types/assistant.types';
import { formatTime } from '../blocks/blocks.utils';
import { firstSentence } from '../pins/firstSentence';
import { Messages } from './investigations.messages';

interface InvestigationListProps {
  investigations: Investigation[];
  // A short line with the root cause, unless it can hold data that the user may not read any more.
  withRootCause?: boolean;
}

// Links to saved investigations.
export const InvestigationList: FC<InvestigationListProps> = ({
  investigations,
  withRootCause = false,
}) => {
  const timezone = useTimezone();

  const renderRootCause = ({ rootCause, beyondAccess }: Investigation) => {
    const line = withRootCause && !beyondAccess && firstSentence(rootCause);
    return (
      line && (
        <Typography variant="inherit" component="span" display="block" noWrap>
          {`${Messages.fields.rootCause}: ${line}`}
        </Typography>
      )
    );
  };

  return (
    <List dense disablePadding>
      {investigations.map((investigation) => {
        const {
          investigationId,
          title,
          status,
          serviceNames,
          author,
          updatedAt,
        } = investigation;
        return (
          <ListItem key={investigationId} disablePadding>
            <ListItemButton
              component={Link}
              to={`${INVESTIGATIONS_PATH}/${investigationId}`}
            >
              <ListItemText
                primary={title}
                secondary={
                  <>
                    {[
                      Messages.statuses[status],
                      serviceNames.join(', '),
                      author,
                      formatTime(updatedAt, timezone, new Date()),
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                    {renderRootCause(investigation)}
                  </>
                }
                slotProps={{
                  primary: { noWrap: true, title },
                  secondary: { noWrap: true },
                }}
                sx={{ my: 0 }}
              />
            </ListItemButton>
          </ListItem>
        );
      })}
    </List>
  );
};
