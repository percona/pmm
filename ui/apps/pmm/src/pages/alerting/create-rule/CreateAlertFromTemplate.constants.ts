import { FilterType, Severity } from 'types/alert-templates.types';
import { Messages } from './CreateAlertFromTemplate.messages';

// Pending period: how long the condition must hold before the alert fires.
export const DEFAULT_PENDING_PERIOD = '1m';
export const PENDING_PERIOD_OPTIONS = [
  '1m',
  '2m',
  '5m',
  '10m',
  '15m',
  '30m',
  '1h',
];

// Evaluation interval mirrors Grafana: a Prometheus duration string with
// quick-pick presets, validated as >= 10s and a multiple of 10s.
export const DEFAULT_INTERVAL = '1m';
export const MIN_INTERVAL_SECONDS = 10;
export const INTERVAL_STEP_SECONDS = 10;
export const EVALUATION_INTERVAL_OPTIONS = [
  '10s',
  '30s',
  '1m',
  '5m',
  '10m',
  '15m',
  '30m',
  '1h',
];

export const SEVERITY_OPTIONS: { value: Severity; label: string }[] = [
  { value: Severity.EMERGENCY, label: 'Emergency' },
  { value: Severity.ALERT, label: 'Alert' },
  { value: Severity.CRITICAL, label: 'Critical' },
  { value: Severity.ERROR, label: 'Error' },
  { value: Severity.WARNING, label: 'Warning' },
  { value: Severity.NOTICE, label: 'Notice' },
  { value: Severity.INFO, label: 'Info' },
  { value: Severity.DEBUG, label: 'Debug' },
];

export const FILTER_TYPE_OPTIONS: { value: FilterType; label: string }[] = [
  { value: FilterType.MATCH, label: Messages.filterTypes.match },
  { value: FilterType.MISMATCH, label: Messages.filterTypes.mismatch },
];
