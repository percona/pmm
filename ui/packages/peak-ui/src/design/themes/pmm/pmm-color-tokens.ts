// PMM's warm neutrals, one set per mode. Text reaches 4.5:1 and controlBorder 3:1 on every surface.
export const pmmColorTokens = {
  light: {
    canvas: '#FBFAF9',
    surface: '#FFFFFF',
    surfaceSubtle: '#F4F3F3',
    border: '#E5E3E3',
    borderStrong: '#CFCCCC',
    controlBorder: '#8A8686',
    text: '#282727',
    textSecondary: '#6B6767',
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
