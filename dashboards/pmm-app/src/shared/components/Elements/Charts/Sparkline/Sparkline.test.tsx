import React from 'react';
import { fireEvent, render } from '@testing-library/react';
import { QueryAnalyticsProvider } from '../../../../../pmm-qan/panel/provider/provider';
import { QueryAnalyticsContext } from '../../../../../pmm-qan/panel/provider/provider.types';
import { Sparkline } from './Sparkline';

jest.mock('shared/components/helpers/notification-manager');

const context = { panelState: { timeZone: 'utc' } } as QueryAnalyticsContext;

describe('Sparkline', () => {
  it('ignores mouse movement and synchronized highlights without data', () => {
    const errors: ErrorEvent[] = [];
    const onError = (e: ErrorEvent) => {
      errors.push(e);
      e.preventDefault();
    };

    window.addEventListener('error', onError);

    const { container } = render(
      <QueryAnalyticsProvider.Provider value={context}>
        <Sparkline metricName="query_time" />
      </QueryAnalyticsProvider.Provider>,
    );

    fireEvent.mouseMove(container.querySelector('canvas') as HTMLCanvasElement);
    document.dispatchEvent(new CustomEvent('sync-graphs', { detail: 3 }));

    window.removeEventListener('error', onError);

    expect(errors).toEqual([]);
  });
});
