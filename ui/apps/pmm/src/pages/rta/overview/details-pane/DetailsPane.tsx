import type { FC, ReactNode } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Refresh from '@mui/icons-material/Refresh';
import { CodeBlock, DetailsPane as PeakDetailsPane } from '@percona/peak-ui';
import type { QueryData } from 'types/rta.types';
import { Messages } from './DetailsPane.messages';
import QueryAndDetails from './QueryAndDetails';

interface Props {
  query?: QueryData;
  // The statement is no longer running: the pane shows it as last seen.
  finished?: boolean;
  isFirstQuery: boolean;
  isLastQuery: boolean;
  onClose: () => void;
  onNext: () => void;
  onPrevious: () => void;
  // Re-reads the list once. Omitted when there is nothing to read, and the button with it.
  onRefresh?: () => void;
}

const DetailsPane: FC<Props> = ({
  query,
  finished = false,
  isFirstQuery,
  isLastQuery,
  onClose,
  onNext,
  onPrevious,
  onRefresh,
}) => {
  const withFinished = (content: ReactNode) => (
    <>
      {finished && (
        <Alert
          severity="info"
          data-testid="details-pane-finished"
          sx={{ mb: 2 }}
        >
          {Messages.finished}
        </Alert>
      )}
      {content}
    </>
  );

  return (
    <PeakDetailsPane
      data-testid="query-details-pane"
      open={!!query}
      onClose={onClose}
      navigation={{
        isFirst: isFirstQuery,
        isLast: isLastQuery,
        next: onNext,
        previous: onPrevious,
      }}
      actions={
        onRefresh && [
          {
            label: Messages.tooltips.refresh,
            icon: <Refresh />,
            onClick: onRefresh,
            buttonProps: {
              'data-testid': 'details-pane-refresh-button',
              'aria-label': Messages.actions.refresh,
            },
          },
        ]
      }
      labels={Messages.tooltips}
      previousButtonProps={{
        'data-testid': 'details-pane-prev-button',
        'aria-label': Messages.actions.previous,
      }}
      nextButtonProps={{
        'data-testid': 'details-pane-next-button',
        'aria-label': Messages.actions.next,
      }}
      closeButtonProps={{
        'data-testid': 'details-pane-close-button',
        'aria-label': Messages.actions.close,
      }}
      sx={{ mt: 2, mx: 2 }}
      tabs={[
        {
          value: 'details',
          label: Messages.tabs.details,
          tabProps: { 'data-testid': 'details-pane-details-tab' },
          content: query && withFinished(<QueryAndDetails queryData={query} />),
        },
        {
          value: 'raw-data',
          label: Messages.tabs.rawData,
          tabProps: { 'data-testid': 'details-pane-raw-data-tab' },
          content:
            query &&
            withFinished(
              <Box
                sx={{
                  flex: 1,
                  minHeight: 0,
                  minWidth: 0,
                  position: 'relative',
                  display: 'grid',
                  gridTemplateRows: '1fr',
                }}
              >
                <CodeBlock
                  language="json"
                  content={query.queryRawJson}
                  copyable
                  wrap
                  // pr keeps the first line clear of the floating copy button.
                  sx={{
                    position: 'absolute',
                    inset: 0,
                    overflowY: 'auto',
                    pr: 5,
                  }}
                  data-testid="query-raw-data"
                />
              </Box>
            ),
        },
      ]}
    />
  );
};

export default DetailsPane;
