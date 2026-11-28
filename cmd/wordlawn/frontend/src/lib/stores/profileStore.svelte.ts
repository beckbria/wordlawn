import { getBackend } from '../bindings';
import { applyFontConfig } from '../fonts';
import type { Config, ConfigPatch, ThemeMode, ZoomAction } from '../types';

const BOOT_STORAGE_KEY = 'wordlawn:boot';

function applyThemeAndZoom(theme: ThemeMode, zoom: number): void {
  if (typeof document === 'undefined') return;
  let resolved: 'dark' | 'light' = theme === 'light' ? 'light' : 'dark';
  if (theme === 'system' && typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    resolved = window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark';
  }
  const root = document.documentElement;
  root.dataset.theme = resolved;
  root.style.colorScheme = resolved;
  const clamped = Math.min(200, Math.max(75, Math.round(zoom)));
  root.style.zoom = clamped === 100 ? '' : String(clamped / 100);
  try {
    window.localStorage.setItem(BOOT_STORAGE_KEY, JSON.stringify({ theme, uiZoom: clamped }));
  } catch {
    // Ignore storage quota / privacy-mode errors.
  }
}

export function createProfileStore() {
  let config = $state<Config>({
    configVersion: '',
    theme: 'dark',
    uiZoom: 100,
    fonts: { uiFont: '', patternFont: '', resultFont: '', defFont: '', baseSize: 14 },
    atMacro: '[aeiou]',
    hashMacro: '[^aeiou]',
    defaultWebProvider: 'onelook',
    webProviders: [],
    dictSearchPaths: [],
    dictionaries: []
  });
  let error = $state<string>('');

  function applyConfig(next: Config) {
    config = next;
    applyThemeAndZoom(next.theme, next.uiZoom);
    applyFontConfig(next.fonts);
  }

  return {
    get config() {
      return config;
    },
    get error() {
      return error;
    },
    async load() {
      try {
        const loaded = await getBackend().getConfig();
        applyConfig(loaded);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async update(patch: ConfigPatch): Promise<boolean> {
      try {
        const updated = await getBackend().updateConfig(patch);
        applyConfig(updated);
        error = '';
        return true;
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
        return false;
      }
    },
    async setTheme(theme: ThemeMode) {
      applyThemeAndZoom(theme, config.uiZoom);
      config = { ...config, theme };
      await this.update({ theme });
    },
    async stepZoom(action: ZoomAction) {
      let nextZoom = config.uiZoom;
      if (action === 'in') nextZoom = Math.min(200, config.uiZoom + 10);
      else if (action === 'out') nextZoom = Math.max(75, config.uiZoom - 10);
      else nextZoom = 100;
      applyThemeAndZoom(config.theme, nextZoom);
      config = { ...config, uiZoom: nextZoom };
      await this.update({ uiZoom: nextZoom });
    },
    async reset(resetDictionaries: boolean) {
      try {
        const next = await getBackend().resetConfig(resetDictionaries);
        applyConfig(next);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    }
  };
}
