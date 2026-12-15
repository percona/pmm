jest.mock('@grafana/data', () => ({ BusEventBase: class {} }));
jest.mock('@grafana/runtime', () => {
  const appEvents = { subscribe: jest.fn(), publish: jest.fn() };

  return { getAppEvents: () => appEvents };
});

import { getAppEvents } from '@grafana/runtime';
import type { CrossFrameMessenger } from '@pmm/shared';
import {
  DashboardStarsChangedEvent,
  RefreshDashboardStarsEvent,
} from 'lib/events';
import { syncDashboardStars } from './stars';

describe('syncDashboardStars', () => {
  const appEvents = getAppEvents() as unknown as {
    subscribe: jest.Mock;
    publish: jest.Mock;
  };
  const messenger = { sendMessage: jest.fn(), addListener: jest.fn() };

  beforeEach(() => {
    jest.clearAllMocks();
    syncDashboardStars(messenger as unknown as CrossFrameMessenger);
  });

  it('tells the PMM UI when Grafana stars or unstars a dashboard', () => {
    expect(appEvents.subscribe).toHaveBeenCalledTimes(1);
    expect(appEvents.subscribe).toHaveBeenCalledWith(
      DashboardStarsChangedEvent,
      expect.any(Function)
    );
    const [, onStarsChanged] = appEvents.subscribe.mock.calls[0];

    onStarsChanged();

    expect(messenger.sendMessage).toHaveBeenCalledTimes(1);
    expect(messenger.sendMessage).toHaveBeenCalledWith({
      type: 'DASHBOARD_STARS_CHANGED',
    });
  });

  it('has Grafana reload its stars when the PMM UI unstars one, without telling it back', () => {
    expect(messenger.addListener).toHaveBeenCalledTimes(1);
    expect(messenger.addListener).toHaveBeenCalledWith({
      type: 'DASHBOARD_STARS_CHANGED',
      onMessage: expect.any(Function),
    });
    const [{ onMessage }] = messenger.addListener.mock.calls[0];

    onMessage();

    expect(appEvents.publish).toHaveBeenCalledTimes(1);
    expect(appEvents.publish).toHaveBeenCalledWith(
      expect.any(RefreshDashboardStarsEvent)
    );
    expect(messenger.sendMessage).not.toHaveBeenCalled();
  });
});
