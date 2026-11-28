<script lang="ts">
  import { getBackend } from '../bindings';
  import { modalTrap } from '../actions/modalTrap';
  import type { BuildDictionaryResult } from '../types';

  interface Props {
    progress: string;
    onClose: () => void;
  }

  let { progress, onClose }: Props = $props();

  let inputPath = $state('');
  let outputPath = $state('');
  let freqPath = $state('');
  let description = $state('');
  let minLen = $state(1);
  let maxLen = $state(64);
  let tsv = $state(false);
  let addToList = $state(true);
  let building = $state(false);
  let error = $state('');
  let result = $state<BuildDictionaryResult | null>(null);

  async function pickInput() {
    try {
      const p = await getBackend().browseInputDictionarySource();
      if (p) {
        inputPath = p;
        if (!outputPath) {
          outputPath = p.replace(/\.[^.]+$/, '') + '.wld';
        }
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function pickFreq() {
    try {
      const p = await getBackend().browseFrequencyFile();
      if (p) freqPath = p;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function pickOutput() {
    try {
      const p = await getBackend().browseSaveWLDFile(outputPath || inputPath);
      if (p) outputPath = p;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    }
  }

  async function runBuild() {
    building = true;
    error = '';
    result = null;
    try {
      result = await getBackend().buildDictionary({
        inputPath,
        outputPath,
        freqPath,
        description,
        minLen,
        maxLen,
        tsv,
        addToList
      });
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      building = false;
    }
  }
</script>

<div
  use:modalTrap={{ onClose, disabled: building }}
  role="dialog"
  aria-modal="true"
  aria-labelledby="builder-modal-title"
  class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
>
  <div
    class="flex w-full max-w-lg flex-col rounded-lg border shadow-xl"
    style="background: var(--wl-surface); border-color: var(--wl-border); color: var(--wl-text);"
  >
    <div class="flex items-center justify-between border-b px-4 py-3" style="border-color: var(--wl-border-subtle);">
      <h2 id="builder-modal-title" class="text-sm font-semibold">Build .wld Dictionary</h2>
      <button type="button" disabled={building} onclick={onClose} class="rounded px-2 py-0.5 text-sm" aria-label="Close builder">×</button>
    </div>

    <div class="p-4 space-y-3 text-xs">
      <div class="space-y-1">
        <label for="build-in">Source File (.txt, .tsv, or .tsd)</label>
        <div class="flex gap-2">
          <input id="build-in" data-autofocus type="text" bind:value={inputPath} class="flex-1 rounded border px-2 py-1 font-mono" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          <button type="button" onclick={() => void pickInput()} class="rounded border px-2 py-1" style="border-color: var(--wl-border);">Browse...</button>
        </div>
      </div>

      <div class="space-y-1">
        <label for="build-freq">Optional Frequency Table (.tsv)</label>
        <div class="flex gap-2">
          <input id="build-freq" type="text" bind:value={freqPath} class="flex-1 rounded border px-2 py-1 font-mono" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          <button type="button" onclick={() => void pickFreq()} class="rounded border px-2 py-1" style="border-color: var(--wl-border);">Browse...</button>
        </div>
      </div>

      <div class="space-y-1">
        <label for="build-out">Output .wld File</label>
        <div class="flex gap-2">
          <input id="build-out" type="text" bind:value={outputPath} class="flex-1 rounded border px-2 py-1 font-mono" style="background: var(--wl-bg); border-color: var(--wl-border);" />
          <button type="button" onclick={() => void pickOutput()} class="rounded border px-2 py-1" style="border-color: var(--wl-border);">Save As...</button>
        </div>
      </div>

      <label class="flex flex-col gap-1">
        <span>Description</span>
        <input type="text" bind:value={description} class="rounded border px-2 py-1" style="background: var(--wl-bg); border-color: var(--wl-border);" />
      </label>

      <div class="flex flex-wrap items-center gap-4">
        <label class="flex items-center gap-1">
          <span>Min Len</span>
          <input type="number" min="1" max="64" bind:value={minLen} class="w-14 rounded border px-1.5 py-0.5" style="background: var(--wl-bg); border-color: var(--wl-border);" />
        </label>
        <label class="flex items-center gap-1">
          <span>Max Len</span>
          <input type="number" min="1" max="64" bind:value={maxLen} class="w-14 rounded border px-1.5 py-0.5" style="background: var(--wl-bg); border-color: var(--wl-border);" />
        </label>
        <label class="flex items-center gap-1"><input type="checkbox" bind:checked={tsv} /> Force TSV</label>
        <label class="flex items-center gap-1"><input type="checkbox" bind:checked={addToList} /> Add after build</label>
      </div>

      {#if building && progress}
        <div style="color: var(--wl-accent);">{progress}</div>
      {/if}
      {#if error}
        <div class="rounded border p-2" style="border-color: var(--wl-danger); color: var(--wl-danger);">{error}</div>
      {/if}
      {#if result}
        <div class="rounded border p-2" style="border-color: var(--wl-success); color: var(--wl-success);">
          Built {result.wordCount.toLocaleString()} words ({(result.fileSize / 1024 / 1024).toFixed(2)} MB).
        </div>
      {/if}
    </div>

    <div class="flex justify-end gap-2 border-t px-4 py-3 text-xs" style="border-color: var(--wl-border-subtle);">
      <button type="button" disabled={building} onclick={onClose} class="rounded border px-3 py-1.5" style="border-color: var(--wl-border);">Close</button>
      <button
        type="button"
        disabled={building || !inputPath.trim() || !outputPath.trim()}
        onclick={() => void runBuild()}
        class="rounded px-3 py-1.5 font-semibold disabled:opacity-40"
        style="background: var(--wl-accent); color: var(--wl-accent-fg);"
      >
        {building ? 'Building...' : 'Build .wld'}
      </button>
    </div>
  </div>
</div>
