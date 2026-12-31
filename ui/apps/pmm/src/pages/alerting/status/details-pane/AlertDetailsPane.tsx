import { FC, useState } from 'react';
import Button from '@mui/material/Button';
import CardContent from '@mui/material/CardContent';
import IconButton from '@mui/material/IconButton';
import Paper from '@mui/material/Paper';
import Slide from '@mui/material/Slide';
import Stack from '@mui/material/Stack';
import Tab from '@mui/material/Tab';
import Tabs from '@mui/material/Tabs';
import Tooltip from '@mui/material/Tooltip';
import AutoAwesomeIcon from '@mui/icons-material/AutoAwesome';
import KeyboardArrowDownOutlinedIcon from '@mui/icons-material/KeyboardArrowDownOutlined';
import KeyboardArrowUpOutlinedIcon from '@mui/icons-material/KeyboardArrowUpOutlined';
import { useEscapeKey } from 'utils/keys.utils';
import { AlertRow, AlertsTableRow } from '../AlertsPage.types';
import AlertDetailsTab from './details/AlertDetailsTab';
import { Messages } from './AlertDetailsPane.messages';
import {
  BottomPanelCloseIcon,
  UseDetailsPaneNavigationResult,
} from '@percona/peak-ui';
import RawDataTab from './raw-data/RawDataTab';
import { isActive } from 'webmcp/assistant/problems/alerts.utils';
import { Messages as ProblemMessages } from 'webmcp/assistant/problems/problems.messages';
import { useAlertDetailsPane } from './AlertDetailsPane.utils';

interface Props extends UseDetailsPaneNavigationResult {
  alert?: AlertsTableRow;
  onClose: () => void;
  // Left out while there is no assistant to ask.
  onInvestigate?: (alert: AlertRow) => void;
}

const AlertDetailsPane: FC<Props> = ({
  alert,
  onClose,
  onInvestigate,
  isFirst,
  isLast,
  next,
  previous,
}) => {
  const [tab, setTab] = useState<'details' | 'raw-data'>('details');
  const details = useAlertDetailsPane(
    alert?.type === 'alert' ? alert : undefined
  );

  const handleClose = () => {
    onClose();
    setTab('details');
  };

  useEscapeKey(handleClose);

  if (alert?.type === 'node') {
    return null;
  }

  return (
    <Slide in={!!details} direction="up">
      <Paper
        data-testid="alert-details-pane"
        aria-hidden={details ? 'false' : 'true'}
        variant="outlined"
        sx={(theme) => ({
          pb: 1,
          px: 3,
          top: -16,
          left: -16,
          right: -16,
          m: 2,
          bottom: theme.spacing(-2),
          position: 'absolute',
          overflow: 'scroll',
          zIndex: theme.zIndex.modal,
        })}
      >
        <Stack
          direction="row"
          justifyContent="space-between"
          sx={{
            borderBottom: 1,
            borderColor: 'divider',
            position: 'sticky',
            top: 0,
            zIndex: 1,
            backgroundColor: 'inherit',
          }}
        >
          <Tabs value={tab} onChange={(_, newValue) => setTab(newValue)}>
            <Tab
              data-testid="alert-details-pane-details-tab"
              value="details"
              label={Messages.tabs.details}
            />
            <Tab
              data-testid="alert-details-pane-raw-data-tab"
              value="raw-data"
              label={Messages.tabs.rawData}
            />
          </Tabs>
          <Stack gap={1} direction="row" alignItems="center">
            {alert && onInvestigate && isActive(alert.rawAlert.state) && (
              <Button
                size="small"
                startIcon={<AutoAwesomeIcon />}
                onClick={() => onInvestigate(alert)}
              >
                {ProblemMessages.investigate}
              </Button>
            )}
            <Tooltip title={Messages.tooltips.previous} arrow>
              <IconButton
                data-testid="alert-details-pane-prev-button"
                aria-label={Messages.actions.previous}
                onClick={previous}
                disabled={isFirst}
              >
                <KeyboardArrowUpOutlinedIcon />
              </IconButton>
            </Tooltip>
            <Tooltip title={Messages.tooltips.next} arrow>
              <IconButton
                data-testid="alert-details-pane-next-button"
                aria-label={Messages.actions.next}
                onClick={next}
                disabled={isLast}
              >
                <KeyboardArrowDownOutlinedIcon />
              </IconButton>
            </Tooltip>
            <Tooltip title={Messages.tooltips.close} arrow>
              <IconButton
                data-testid="alert-details-pane-close-button"
                aria-label={Messages.actions.close}
                onClick={handleClose}
              >
                <BottomPanelCloseIcon />
              </IconButton>
            </Tooltip>
          </Stack>
        </Stack>
        {details ? (
          <CardContent
            sx={{
              p: 0,
              pt: 3,
              flexGrow: 1,
              minHeight: 300,
              overflowY: 'auto',
              overflowX: 'hidden',
            }}
          >
            {tab === 'details' && <AlertDetailsTab details={details} />}
            {tab === 'raw-data' && <RawDataTab details={details} />}
          </CardContent>
        ) : null}
      </Paper>
    </Slide>
  );
};

export default AlertDetailsPane;
