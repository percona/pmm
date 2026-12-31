import { AlertRow, AlertsTableRow } from '../AlertsPage.types';

export interface AlertStatusTableProps {
  rows: AlertRow[];
  onNavigableRowsChange: (rows: AlertsTableRow[]) => void;
  onOpenDetail: (row: AlertsTableRow) => void;
  // Left out while there is no assistant to ask.
  onInvestigate?: (row: AlertRow) => void;
}
