<script lang="ts">
  import { modalTrap } from '../actions/modalTrap';
  import type { Config, ConfigPatch, ThemeMode, WebProvider } from '../types';

  interface Props {
    config: Config;
    error: string;
    onSave: (patch: ConfigPatch) => Promise<boolean>;
    onReset: () => Promise<void>;
    onClose: () => void;
  }

  let { config, error, onSave, onReset, onClose }: Props = $props();

  let theme = $state<ThemeMode>('dark');
  let uiZoom = $state<number>(100);
  let atMacro = $state<string>('[aeiou]');
  let hashMacro = $state<string>('[^aeiou]');
  let uiFont = $state<string>('');
  let patternFont = $state<string>('');
  let resultFont = $state<string>('');
  let defFont = $state<string>('');
  let baseSize = $state<number>(14);
  let providers = $state<WebProvider[]>([]);
  let saving = $state<boolean>(false);

  $effect(() => {
    theme = config.theme;
    uiZoom = config.uiZoom;
    atMacro = config.atMacro;
    hashMacro = config.hashMacro;
    uiFont = config.fonts.uiFont;
    patternFont = config.fonts.patternFont;
    resultFont = config.fonts.resultFont;
    defFont = config.fonts.defFont;
    baseSize = config.fonts.baseSize;
    providers = config.webProviders.map((p) => ({ ...p }));
  });

  function addProvider() {
    providers = [...providers, { id: `custom-${providers.length + 1}`, name: 'Custom', urlTemplate: 'https://example.com/?q={entry}' }];
  }

  function removeProvider(idx: number) {
    providers = providers.filter((_, i) => i !== idx);
  }

  async function submit() {
    saving = true;
    const ok = await onSave({
      theme,
      uiZoom,
      atMacro,
      hashMacro,
      fonts: { uiFont, patternFont, resultFont, defFont, baseSize },
      webProviders: providers
    });
    saving = false;
    if (ok) onClose();
  }
</script>

<div
  use:modalTrap={{ onClose, disabled: saving }}
  role="dialog"
  aria-modal="true"
  aria-labelledby="settings-modal-title"
  class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
>
  <div
    class="flex max-h-[85vh] w-full max-w-xl flex-col rounded-lg border shadow-xl"
    style="background: var(--wl-surface); border-color: var(--wl-border); color: var(--wl-text);"
  >
    <div class="flex items-center justify-between border-b px-4 py-3" style="border-color: var(--wl-border-subtle);">
      <h2 id="settings-modal-title" class="text-sm font-semibold">Preferences</h2>
      <button type="button" onclick={onClose} class="rounded px-2 py-0.5 text-sm" aria-label="Close settings">×</button>
    </div>

    <div class="flex-1 overflow-y-auto p-4 space-y-4 text-xs">
      {#if error}
        <div class="rounded border p-2" style="border-color: var(--wl-danger); color: var(--wl-danger);">{error}</div>
      {/if}

      <div class="grid grid-cols-2 gap-3">
        <label class="flex flex-col gap-1">
          <span>Theme</span>
          <select
            data-autofocus
            bind:value={theme}
            class="rounded border px-2 py-1"
            style="background: var(--wl-bg); border-color: var(--wl-border);"
          >
            <option value="dark">Dark</option>
            <option value="light">Light</option>
            <option value="system">System</option>
          </select>
        </label>

        <label class="flex flex-col gap-1">
          <span>UI Zoom ({uiZoom}%)</span>
          <input type="range" min="75" max="200" step="5" bind:value={uiZoom} />
        </label>
      </div>

      <div class="grid grid-cols-2 gap-3">
        <label class="flex flex-col gap-1">
          <span>At-Sign Macro (@)</span>
          <input type="text" bind:value={atMacro} class="rounded border px-2 py-1 font-mono" style="background: var(--wl-bg); border-color: var(--wl-border);" />
        </label>
        <label class="flex flex-col gap-1">
          <span>Hash Macro (#)</span>
          <input type="text" bind:value={hashMacro} class="rounded border px-2 py-1 font-mono" style="background: var(--wl-bg); border-color: var(--wl-border);" />
        </label>
      </div>

      <fieldset class="space-y-2 rounded border p-3" style="border-color: var(--wl-border-subtle);">
        <legend class="px-1 font-semibold">Fonts</legend>
        <div class="grid grid-cols-2 gap-2">
          <label class="flex flex-col gap-1">
            <span>UI Font</span>
            <input type="text" bind:value={uiFont} placeholder="System default" class="rounded border px-2 py-1" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          </label>
          <label class="flex flex-col gap-1">
            <span>Pattern Font</span>
            <input type="text" bind:value={patternFont} placeholder="Monospace default" class="rounded border px-2 py-1" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          </label>
          <label class="flex flex-col gap-1">
            <span>Results Font</span>
            <input type="text" bind:value={resultFont} placeholder="Monospace default" class="rounded border px-2 py-1" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          </label>
          <label class="flex flex-col gap-1">
            <span>Base Size (px)</span>
            <input type="number" min="10" max="28" bind:value={baseSize} class="rounded border px-2 py-1" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          </label>
        </div>
      </fieldset>

      <fieldset class="space-y-2 rounded border p-3" style="border-color: var(--wl-border-subtle);">
        <legend class="px-1 font-semibold">Web Lookup Providers (&#123;entry&#125;)</legend>
        {#each providers as p, idx (idx)}
          <div class="flex items-center gap-1.5">
            <input type="text" bind:value={p.name} placeholder="Name" class="w-28 rounded border px-2 py-1" style="background: var(--wl-bg); border-color: var(--wl-border);" />
            <input type="text" bind:value={p.urlTemplate} placeholder={"https://.../{entry}"} class="flex-1 rounded border px-2 py-1 font-mono" style="background: var(--wl-bg); border-color: var(--wl-border);" />
            <button type="button" onclick={() => removeProvider(idx)} class="rounded px-1.5 py-1" style="color: var(--wl-danger);" aria-label="Remove provider">×</button>
          </div>
        {/each}
        <button type="button" onclick={addProvider} class="rounded border px-2 py-1" style="border-color: var(--wl-border);">+ Add Provider</button>
      </fieldset>
    </div>

    <div class="flex items-center justify-between border-t px-4 py-3 text-xs" style="border-color: var(--wl-border-subtle);">
      <button type="button" onclick={() => void onReset()} class="rounded border px-3 py-1.5" style="border-color: var(--wl-border);">Reset Defaults</button>
      <div class="flex gap-2">
        <button type="button" onclick={onClose} class="rounded border px-3 py-1.5" style="border-color: var(--wl-border);">Cancel</button>
        <button type="button" disabled={saving} onclick={() => void submit()} class="rounded px-3 py-1.5 font-semibold" style="background: var(--wl-accent); color: var(--wl-accent-fg);">
          {saving ? 'Saving...' : 'Save'}
        </button>
      </div>
    </div>
  </div>
</div>
