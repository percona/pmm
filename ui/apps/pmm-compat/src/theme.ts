import { createTheme, getThemeById, type GrafanaTheme2 } from '@grafana/data';
import { config, getAppEvents, ThemeChangedEvent } from '@grafana/runtime';
import { ColorMode } from '@pmm/shared';

// PROTOTYPE: mirrors pmmRefreshTokens from @percona/peak-ui, so Grafana's chrome and panels
// sit on the same surfaces, borders and accent as PMM UI. A real version would share one
// token source instead of copying values.
const PMM_GRAFANA_TOKENS = {
  light: {
    primary: '#653DF4',
    canvas: '#FBFAF9',
    surface: '#FFFFFF',
    surfaceSubtle: '#F4F3F3',
    border: '#E5E3E3',
    borderStrong: '#CFCCCC',
    text: '#282727',
    textSecondary: '#6B6767',
    textDisabled: '#A19D9D',
  },
  dark: {
    primary: '#B6B2FF',
    canvas: '#1D1C1C',
    surface: '#262525',
    surfaceSubtle: '#2E2D2D',
    border: '#3B3939',
    borderStrong: '#555252',
    text: '#ECEBEA',
    textSecondary: '#A9A5A4',
    textDisabled: '#7A7676',
  },
} as const;

const isClassicTheme = (): boolean => {
  try {
    return localStorage.getItem('pmmClassicTheme') === '1';
  } catch {
    return false;
  }
};

const createPmmTheme = (mode: ColorMode): GrafanaTheme2 => {
  if (isClassicTheme()) {
    return getThemeById(mode);
  }

  const t = PMM_GRAFANA_TOKENS[mode];

  return createTheme({
    name: mode === 'dark' ? 'PMM Dark' : 'PMM Light',
    colors: {
      mode,
      primary: { main: t.primary },
      text: {
        primary: t.text,
        secondary: t.textSecondary,
        disabled: t.textDisabled,
      },
      background: {
        canvas: t.canvas,
        primary: t.surface,
        secondary: t.surfaceSubtle,
        elevated: t.surface,
      },
      border: {
        weak: t.border,
        medium: t.borderStrong,
        strong: t.textSecondary,
      },
    },
    shape: { borderRadius: 8 },
  });
};

/**
 * Apply the PMM Grafana theme for a mode and ensure the proper CSS bundle is loaded.
 * Based on Grafana's public/app/core/services/theme.ts (trimmed).
 */
const applyGrafanaTheme = async (mode: ColorMode): Promise<GrafanaTheme2> => {
  const oldTheme = config.theme2;
  const newTheme = createPmmTheme(mode);

  // Publish Grafana ThemeChangedEvent so Grafana UI re-themes itself
  getAppEvents().publish(new ThemeChangedEvent(newTheme));

  // If mode actually changed, ensure the correct CSS bundle is present
  if (oldTheme.colors.mode !== newTheme.colors.mode) {
    const cssHref = config.bootData.assets[newTheme.colors.mode];
    if (cssHref) {
      const newCssLink = document.createElement('link');
      newCssLink.rel = 'stylesheet';
      newCssLink.href = cssHref;
      newCssLink.onload = () => {
        // Remove the opposite mode's stylesheet once the new one is safely loaded
        const links = Array.from(
          document.querySelectorAll('link[rel="stylesheet"]')
        ) as HTMLLinkElement[];
        for (const link of links) {
          if (link !== newCssLink && typeof link.href === 'string') {
            const isOldDark =
              oldTheme.colors.mode === 'dark' && link.href.includes('/dark.');
            const isOldLight =
              oldTheme.colors.mode === 'light' && link.href.includes('/light.');
            if (isOldDark || isOldLight) {
              link.parentElement?.removeChild(link);
            }
          }
        }
      };
      document.head.appendChild(newCssLink);
    }
  }

  return newTheme;
};

/**
 * Public API kept for callers inside this plugin (no HTML attributes here).
 */
export const changeTheme = async (themeId: 'light' | 'dark'): Promise<void> => {
  await applyGrafanaTheme(themeId);
};
