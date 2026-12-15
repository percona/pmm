import { CrossFrameMessenger } from '@pmm/shared';

const messenger = new CrossFrameMessenger('PMM');

export const GRAFANA_IFRAME_SELECTOR = '#grafana-iframe';

/** Talks to the main Grafana iframe only: chart and panel iframes run pmm-compat too, and their location and title must not drive the shell. */
export const registerGrafanaMessenger = () =>
  messenger
    .setTargetWindow(undefined, GRAFANA_IFRAME_SELECTOR)
    .acceptOnlyFrom(GRAFANA_IFRAME_SELECTOR)
    .register();

export default messenger;
