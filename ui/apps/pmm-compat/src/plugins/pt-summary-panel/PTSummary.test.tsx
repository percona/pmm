import { describe, it, expect } from '@jest/globals';
import { createTheme, type PanelProps } from '@grafana/data';
import { render, screen } from '@testing-library/react';
import React from 'react';
import { PTSummaryPanel } from './PTSummary';

const renderPanel = (series: unknown[]) =>
  render(
    <PTSummaryPanel {...({ data: { series } } as unknown as PanelProps)} />
  );

describe('PTSummaryPanel', () => {
  it('renders the summary value', () => {
    renderPanel([{ fields: [{ name: 'summary', values: ['Test data'] }] }]);

    expect(screen.getByTestId('pt-summary-fingerprint').textContent).toBe(
      'Test data'
    );
  });

  it('colors the summary with the theme text color', () => {
    renderPanel([{ fields: [{ name: 'summary', values: ['Test data'] }] }]);

    expect(
      getComputedStyle(screen.getByTestId('pt-summary-fingerprint')).color
    ).toBe(createTheme().colors.text.primary);
  });

  it('renders an empty block without data', () => {
    renderPanel([]);

    expect(screen.getByTestId('pt-summary-fingerprint').textContent).toBe('');
  });
});
