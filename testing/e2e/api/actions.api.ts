import { APIRequestContext, expect } from '@playwright/test';
import apiEndpoints from '@helpers/apiEndpoints';
import { Timeouts } from '@helpers/timeouts';
import { ActionResponse, ActionResult, ServiceSummaryAction, StartActionBody } from '@interfaces/actions';

export default class ActionsApi {
  constructor(private request: APIRequestContext) {}

  startNodeSummary = async (
    headers: Record<string, string>,
    nodeId: string,
    path: string = apiEndpoints.actions.startNodeAction,
  ) => await this.post(path, headers, { node_id: nodeId });

  startServiceSummary = async (
    headers: Record<string, string>,
    action: ServiceSummaryAction,
    serviceId: string,
  ) =>
    await this.post(apiEndpoints.actions.startServiceAction, headers, {
      [action]: { service_id: serviceId },
    });

  waitForResult = async (headers: Record<string, string>, actionId: string): Promise<ActionResult> => {
    let result: ActionResult = {};

    await expect
      .poll(
        async () => {
          const response = await this.request.get(`${apiEndpoints.actions.action}/${actionId}`, { headers });

          result = (await response.json().catch(() => ({}))) as ActionResult;

          return { done: result.done ?? false, status: response.status() };
        },
        {
          intervals: [Timeouts.FIVE_SECONDS],
          message: `Action ${actionId} must finish`,
          timeout: Timeouts.ONE_MINUTE,
        },
      )
      .toEqual({ done: true, status: 200 });

    return result;
  };

  private post = async (
    path: string,
    headers: Record<string, string>,
    data: unknown,
  ): Promise<ActionResponse<StartActionBody>> => {
    const response = await this.request.post(path, { data, headers });
    const body = (await response.json().catch(() => ({}))) as StartActionBody;

    return { body, status: response.status(), text: await response.text() };
  };
}
