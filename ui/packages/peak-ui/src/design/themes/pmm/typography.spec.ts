import { createTheme, type PaletteMode } from '@mui/material/styles';
import { describe, expect, it } from 'vitest';
import pmmThemeOptions from './PmmTheme';

const MODES: PaletteMode[] = ['light', 'dark'];

describe.each(MODES)('pmm theme typography in %s mode', (mode) => {
  const theme = createTheme(pmmThemeOptions(mode));
  const { breakpoints, typography } = theme;

  it('sets body text in Inter', () => {
    expect(typography.fontFamily).toMatch(/^'Inter', 'Inter Variable',/);
    expect(typography.body1.fontFamily).toBe(typography.fontFamily);
    expect(typography.button.fontFamily).toBe(typography.fontFamily);
  });

  it('keeps 14px body text', () => {
    expect(typography.body1.fontSize).toBe('0.875rem');
    expect(typography.body2.fontSize).toBe('0.8125rem');
  });

  it.each([
    ['h1', '2rem'],
    ['h2', '1.75rem'],
    ['h3', '1.5rem'],
    ['h4', '1.5rem'],
    ['h5', '1.0625rem'],
    ['h6', '0.9375rem'],
  ] as const)('renders %s at %s on every width', (variant, fontSize) => {
    const style = typography[variant] as Record<string, { fontSize?: string }>;

    expect(style[breakpoints.down('sm')].fontSize).toBe(fontSize);
    expect(style[breakpoints.up('sm')].fontSize).toBe(fontSize);
  });
});
