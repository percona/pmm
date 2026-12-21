import messenger, { registerGrafanaMessenger } from './messenger';

describe('registerGrafanaMessenger', () => {
  afterEach(() => {
    messenger.unregister();
    document.body.innerHTML = '';
  });

  it('listens to the main Grafana iframe only', () => {
    const grafana = document.createElement('iframe');
    grafana.id = 'grafana-iframe';
    const chart = document.createElement('iframe');
    document.body.append(grafana, chart);
    const onMessage = vi.fn();
    registerGrafanaMessenger();
    messenger.addListener({ type: 'LOCATION_CHANGE', onMessage });
    const data = {
      type: 'LOCATION_CHANGE',
      payload: { pathname: '/graph/d-solo/x' },
    };

    window.dispatchEvent(
      new MessageEvent('message', { data, source: chart.contentWindow })
    );
    expect(onMessage).not.toHaveBeenCalled();

    window.dispatchEvent(
      new MessageEvent('message', { data, source: grafana.contentWindow })
    );
    expect(onMessage).toHaveBeenCalledWith(data);
  });
});
