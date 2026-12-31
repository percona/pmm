import Button from '@mui/material/Button';
import Tooltip from '@mui/material/Tooltip';
import type { FC } from 'react';
import { type ExportOptions, useExportActions } from './useExportActions';

interface ExportButtonsProps extends ExportOptions {
  // While the data loads.
  disabled?: boolean;
}

export const ExportButtons: FC<ExportButtonsProps> = ({
  disabled,
  ...options
}) =>
  useExportActions(options).map(({ label, icon, help, onClick }) => (
    <Tooltip key={label} title={help} describeChild>
      {/* A tooltip needs a child that is not disabled. */}
      <span>
        <Button
          size="small"
          startIcon={icon}
          disabled={disabled}
          onClick={onClick}
        >
          {label}
        </Button>
      </span>
    </Tooltip>
  ));
