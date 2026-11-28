import type { FontConfig } from './types';

const DEFAULT_UI_FONT = 'system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif';
const DEFAULT_MONO_FONT = 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace';

/**
 * Strips CSS injection / breakout characters from user-supplied font family strings
 * before writing them to CSS custom properties or inline styles.
 */
export function sanitizeFontFamily(raw: string | undefined, fallback: string): string {
  if (!raw) return fallback;
  const cleaned = raw.replace(/[;{}()\\"'<>]/g, '').trim();
  return cleaned.length > 0 ? cleaned : fallback;
}

export function applyFontConfig(fonts: FontConfig | undefined): void {
  if (typeof document === 'undefined' || !fonts) return;
  const root = document.documentElement;
  root.style.setProperty('--wl-font-ui', sanitizeFontFamily(fonts.uiFont, DEFAULT_UI_FONT));
  root.style.setProperty('--wl-font-pattern', sanitizeFontFamily(fonts.patternFont, DEFAULT_MONO_FONT));
  root.style.setProperty('--wl-font-result', sanitizeFontFamily(fonts.resultFont, DEFAULT_MONO_FONT));
  root.style.setProperty('--wl-font-def', sanitizeFontFamily(fonts.defFont, DEFAULT_UI_FONT));
  const size = Math.min(28, Math.max(10, Math.round(fonts.baseSize || 14)));
  root.style.setProperty('--wl-font-size', `${size}px`);
}
