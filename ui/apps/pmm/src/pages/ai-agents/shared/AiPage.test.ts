import { createTheme } from '@mui/material/styles';
import { pmmThemeOptions } from '@percona/peak-ui';
import { aiPageTheme } from './AiPage';

const scoped = (mode: 'light' | 'dark') =>
  aiPageTheme(createTheme(pmmThemeOptions(mode)));

const outlinedChip = (mode: 'light' | 'dark', color: string) => {
  const theme = scoped(mode);
  const outlined = theme.components?.MuiChip?.styleOverrides?.outlined as (
    props: object
  ) => { color: string; borderColor: string };
  return { theme, style: outlined({ ownerState: { color }, theme }) };
};

describe('aiPageTheme', () => {
  it('draws outlined chips in the dark tone on white, and the light tone on black', () => {
    const light = outlinedChip('light', 'success');
    const dark = outlinedChip('dark', 'success');

    expect(light.style.color).toBe(light.theme.palette.success.dark);
    expect(dark.style.color).toBe(dark.theme.palette.success.light);
  });

  it('reads larger than the shared theme', () => {
    const theme = scoped('light');

    expect(theme.typography.body2.fontSize).toBe(theme.typography.pxToRem(15));
    expect(theme.typography.caption.fontSize).toBe(
      theme.typography.pxToRem(14)
    );
  });
});
