import {
  type DataQueryRequest,
  type DataQueryResponse,
  DataSourceApi,
  FieldType,
  toDataFrame,
} from '@grafana/data';
import { getActionResult, startPTSummaryAction } from './PTSummary.service';
import { DatasourceType } from './PTSummary.types';
import { getQueryType } from './PTSummary.utils';

const newDataFrame = (value: string): DataQueryResponse => ({
  data: [
    toDataFrame({
      fields: [{ name: 'summary', values: [value], type: FieldType.string }],
    }),
  ],
});

export class PTSummaryDataSource extends DataSourceApi {
  async query(options: DataQueryRequest): Promise<DataQueryResponse> {
    const { type = DatasourceType.node, variableName } = getQueryType(
      options.targets[0]
    );

    try {
      const actionId = await startPTSummaryAction(type, variableName);

      if (!actionId) {
        return newDataFrame('error');
      }

      const result = await getActionResult(actionId);

      return newDataFrame(
        [result.value, result.error].filter(Boolean).join('\n\n')
      );
    } catch (error) {
      return newDataFrame(
        error instanceof Error ? error.message : String(error)
      );
    }
  }

  async testDatasource() {
    return { status: 'success', message: 'Success' } as const;
  }
}
