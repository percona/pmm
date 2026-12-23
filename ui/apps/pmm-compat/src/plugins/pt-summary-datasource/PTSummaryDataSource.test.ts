import {
  type DataQueryRequest,
  type DataSourceInstanceSettings,
  FieldType,
  toDataFrame,
} from '@grafana/data';
import { getActionResult, startPTSummaryAction } from './PTSummary.service';
import { DatasourceType } from './PTSummary.types';
import { PTSummaryDataSource } from './PTSummaryDataSource';

jest.mock('./PTSummary.service');

const startMock = jest.mocked(startPTSummaryAction);
const resultMock = jest.mocked(getActionResult);

const expected = (value: string) => ({
  data: [
    toDataFrame({
      fields: [{ name: 'summary', values: [value], type: FieldType.string }],
    }),
  ],
});

const query = (target: object) =>
  new PTSummaryDataSource({} as DataSourceInstanceSettings).query({
    targets: [{ refId: 'A', ...target }],
  } as unknown as DataQueryRequest);

beforeEach(() => {
  startMock.mockReset();
  resultMock.mockReset();
});

describe('PTSummaryDataSource', () => {
  it('runs the node summary for a target without a query type', async () => {
    startMock.mockResolvedValueOnce('a1');
    resultMock.mockResolvedValueOnce({ value: 'node out', error: '' });

    await expect(
      query({ datasource: 'PTSummary', nodeId: '$node_id' })
    ).resolves.toEqual(expected('node out'));

    expect(startMock).toHaveBeenCalledWith(DatasourceType.node, undefined);
    expect(resultMock).toHaveBeenCalledWith('a1');
  });

  it.each([
    DatasourceType.mysql,
    DatasourceType.postgresql,
    DatasourceType.mongodb,
  ])('runs the %s summary with the target variable', async (type) => {
    startMock.mockResolvedValueOnce('a1');
    resultMock.mockResolvedValueOnce({ value: `${type} out`, error: '' });

    await expect(
      query({ queryType: { type, variableName: 'service_id' } })
    ).resolves.toEqual(expected(`${type} out`));

    expect(startMock).toHaveBeenCalledWith(type, 'service_id');
  });

  it('shows the action error when there is no output', async () => {
    startMock.mockResolvedValueOnce('a1');
    resultMock.mockResolvedValueOnce({ value: '', error: 'boom' });

    await expect(query({ queryType: { type: 'mysql' } })).resolves.toEqual(
      expected('boom')
    );
  });

  it('shows the partial output and the action error', async () => {
    startMock.mockResolvedValueOnce('a1');
    resultMock.mockResolvedValueOnce({
      value: 'partial out',
      error: 'signal: killed',
    });

    await expect(query({ queryType: { type: 'mysql' } })).resolves.toEqual(
      expected('partial out\n\nsignal: killed')
    );
  });

  it('shows the message when starting the action fails', async () => {
    startMock.mockRejectedValueOnce(new Error('Service not found'));

    await expect(query({ queryType: { type: 'mysql' } })).resolves.toEqual(
      expected('Service not found')
    );
  });

  it('says so when no action was started', async () => {
    startMock.mockResolvedValueOnce(undefined);

    await expect(query({ queryType: { type: 'mysql' } })).resolves.toEqual(
      expected("PMM didn't start the action")
    );

    expect(resultMock).not.toHaveBeenCalled();
  });

  it('passes the datasource test', async () => {
    await expect(
      new PTSummaryDataSource({} as DataSourceInstanceSettings).testDatasource()
    ).resolves.toEqual({
      status: 'success',
      message: 'Success',
    });
  });
});
