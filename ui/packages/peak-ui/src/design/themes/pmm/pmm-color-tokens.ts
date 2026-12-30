import { primitives } from '../base';

const { black } = primitives.primary;

// PMM's warm neutrals, one set per mode. Text reaches 4.5:1 and controlBorder 3:1 on every surface.
// Literals are shades the neutral scale has no step for: the off-white canvas and dark's charcoals.
export const pmmColorTokens = {
  light: {
    canvas: '#FBFAF9',
    surface: '#FFFFFF',
    surfaceSubtle: black[50],
    border: black[100],
    borderStrong: black[200],
    controlBorder: black[400],
    text: black[950],
    textSecondary: black[500],
    textDisabled: '#A19D9D',
    hover: 'rgba(40, 39, 39, 0.04)',
    selected: 'rgba(40, 39, 39, 0.07)',
  },
  dark: {
    canvas: '#1D1C1C',
    surface: '#262525',
    surfaceSubtle: '#2E2D2D',
    border: '#3B3939',
    borderStrong: '#555252',
    controlBorder: '#7E7A7A',
    text: '#ECEBEA',
    textSecondary: '#A9A5A4',
    textDisabled: '#7A7676',
    hover: 'rgba(236, 235, 234, 0.06)',
    selected: 'rgba(236, 235, 234, 0.09)',
  },
} as const;

export type PmmColorTokens = (typeof pmmColorTokens)['light' | 'dark'];
