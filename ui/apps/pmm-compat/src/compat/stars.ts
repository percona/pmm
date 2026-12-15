import { getAppEvents } from '@grafana/runtime';
import type { CrossFrameMessenger } from '@pmm/shared';
import {
  DashboardStarsChangedEvent,
  RefreshDashboardStarsEvent,
} from 'lib/events';

// Tells the PMM UI when Grafana stars or unstars a dashboard, and Grafana when
// the PMM UI does.
export const syncDashboardStars = (messenger: CrossFrameMessenger) => {
  getAppEvents().subscribe(DashboardStarsChangedEvent, () =>
    messenger.sendMessage({ type: 'DASHBOARD_STARS_CHANGED' })
  );

  messenger.addListener({
    type: 'DASHBOARD_STARS_CHANGED',
    onMessage: () => getAppEvents().publish(new RefreshDashboardStarsEvent()),
  });
};
