import CssBaseline from '@mui/material/CssBaseline';
import { createTheme, ThemeProvider, useTheme } from '@mui/material/styles';
import { pmmThemeOptions } from '@percona/peak-ui';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { TEST_USER_ADMIN } from 'utils/testStubs';
import { TestWrapper } from 'utils/testWrapper';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Printable } from './Printable';
import { usePrint } from './usePrint';

const DARK_THEME = createTheme(pmmThemeOptions('dark'));

const Mode = () => <output>{useTheme().palette.mode}</output>;

const Content = () => {
  const { isPrinting, print } = usePrint();
  return (
    <Printable title="Overview" details="Last hour" isPrinting={isPrinting}>
      <button onClick={print}>Print</button>
      <Mode />
      <code>SELECT 1</code>
    </Printable>
  );
};

const renderContent = () =>
  render(
    <TestWrapper
      userContext={{
        isLoading: false,
        user: { ...TEST_USER_ADMIN, preferences: { timezone: 'Asia/Tokyo' } },
      }}
    >
      <ThemeProvider theme={DARK_THEME}>
        <CssBaseline />
        <Content />
      </ThemeProvider>
    </TestWrapper>
  );

const mode = () => screen.getByRole('status').textContent;
const heading = () => screen.queryByRole('heading', { name: 'Overview' });
const codeColor = () => getComputedStyle(screen.getByText('SELECT 1')).color;
const print = vi.fn();

beforeEach(() => {
  vi.useFakeTimers({ now: new Date('2026-12-30T20:00:00Z') });
  vi.stubGlobal('print', print.mockReset());
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('is ready for paper as soon as the browser asks, and back after it', () => {
  renderContent();
  expect(heading()).not.toBeInTheDocument();
  expect(mode()).toBe('dark');

  // Not in act, which would hide a change that comes too late.
  window.dispatchEvent(new Event('beforeprint'));

  expect(heading()).toBeInTheDocument();
  expect(screen.getByText('Last hour')).toBeInTheDocument();
  expect(
    screen.getByText('Printed by admin, Dec 31, 2026, 05:00 (Asia/Tokyo)')
  ).toBeInTheDocument();
  expect(mode()).toBe('light');

  act(() => void window.dispatchEvent(new Event('afterprint')));

  expect(heading()).not.toBeInTheDocument();
  expect(mode()).toBe('dark');
});

it('prints code in light colors', () => {
  renderContent();
  const onScreen = codeColor();

  window.dispatchEvent(new Event('beforeprint'));

  expect(codeColor()).not.toBe(onScreen);

  act(() => void window.dispatchEvent(new Event('afterprint')));

  expect(codeColor()).toBe(onScreen);
});

it('gives the charts time to redraw before it prints', () => {
  renderContent();

  fireEvent.click(screen.getByRole('button', { name: 'Print' }));

  expect(heading()).toBeInTheDocument();
  vi.advanceTimersByTime(500);
  expect(print).not.toHaveBeenCalled();
  vi.advanceTimersByTime(100);
  expect(print).toHaveBeenCalledOnce();
});

it('does not print a page that was left', () => {
  const { unmount } = renderContent();

  fireEvent.click(screen.getByRole('button', { name: 'Print' }));
  unmount();
  vi.advanceTimersByTime(1000);

  expect(print).not.toHaveBeenCalled();
});
