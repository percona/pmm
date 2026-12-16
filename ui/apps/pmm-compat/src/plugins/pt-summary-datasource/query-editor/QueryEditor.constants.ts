import type { SelectableValue } from '@grafana/data';
import { DatasourceType } from '../PTSummary.types';
import { Messages } from './QueryEditor.messages';

export const DATASOURCES: Array<SelectableValue<DatasourceType>> = [
  {
    value: DatasourceType.node,
    label: Messages.labels.nodePTSummary,
  },
  {
    value: DatasourceType.mysql,
    label: Messages.labels.mysqlPTSummary,
  },
  {
    value: DatasourceType.postgresql,
    label: Messages.labels.postgresqlPTSummary,
  },
  {
    value: DatasourceType.mongodb,
    label: Messages.labels.mongodbPTSummary,
  },
];
