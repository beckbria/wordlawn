<script lang="ts">
  import type { DictionaryInfo } from '../types';

  interface Props {
    dictionaries: DictionaryInfo[];
    onToggle: (id: string, enabled: boolean) => void;
    onMove: (id: string, delta: -1 | 1) => void;
    onInsertAlias: (alias: string) => void;
    onBrowseWords: (dict: DictionaryInfo) => void;
    onOpenDir: (id: string) => void;
    onRemove: (id: string) => void;
    onAddFiles: () => void;
    onAddDirectory: () => void;
    onOpenBuilder: () => void;
  }

  let {
    dictionaries,
    onToggle,
    onMove,
    onInsertAlias,
    onBrowseWords,
    onOpenDir,
    onRemove,
    onAddFiles,
    onAddDirectory,
    onOpenBuilder
  }: Props = $props();
</script>

<aside
  aria-label="Dictionaries"
  class="flex h-full w-64 shrink-0 flex-col border-r"
  style="background: var(--wl-surface); border-color: var(--wl-border-subtle);"
>
  <div class="flex items-center justify-between border-b px-3 py-2" style="border-color: var(--wl-border-subtle);">
    <h2 class="text-xs font-semibold uppercase tracking-wide" style="color: var(--wl-text-muted);">
      Dictionaries ({dictionaries.length})
    </h2>
    <div class="flex items-center gap-1">
      <button
        type="button"
        onclick={onAddFiles}
        class="rounded border px-1.5 py-0.5 text-xs"
        style="border-color: var(--wl-border); color: var(--wl-text);"
        title="Add .wld dictionary files (Ctrl+O)"
      >
        + Add
      </button>
      <button
        type="button"
        onclick={onOpenBuilder}
        class="rounded border px-1.5 py-0.5 text-xs"
        style="border-color: var(--wl-border); color: var(--wl-text);"
        title="Build .wld dictionary (Ctrl+Shift+B)"
      >
        Build
      </button>
    </div>
  </div>

  <div class="flex-1 overflow-y-auto p-2 space-y-1.5">
    {#if dictionaries.length === 0}
      <div class="rounded border border-dashed p-3 text-xs" style="border-color: var(--wl-border); color: var(--wl-text-muted);">
        No `.wld` dictionaries loaded. Click <strong>+ Add</strong> or <strong>Build</strong> to import `.txt`, `.tsv`, or `.tsd` files.
      </div>
    {:else}
      {#each dictionaries as d, idx (d.id)}
        <div
          class="rounded border p-2 text-xs"
          style="background: var(--wl-bg); border-color: var(--wl-border-subtle);"
        >
          <div class="flex items-start gap-2">
            <input
              type="checkbox"
              checked={d.enabled}
              onchange={(e) => onToggle(d.id, (e.currentTarget as HTMLInputElement).checked)}
              aria-label={`Enable ${d.name}`}
              class="mt-0.5"
            />
            <div class="min-w-0 flex-1">
              <div class="truncate font-medium" style="color: var(--wl-text);" title={d.name}>
                {d.name}
              </div>
              <div class="mt-1 flex flex-wrap items-center gap-1" style="color: var(--wl-text-muted);">
                <button
                  type="button"
                  onclick={() => onInsertAlias(d.alias)}
                  class="rounded px-1 py-0.2 font-mono text-[11px]"
                  style="background: var(--wl-badge-bg); color: var(--wl-badge-text);"
                  title={`Insert ${d.alias}:: into query`}
                >
                  {d.alias}::
                </button>
                <span>{d.wordCount.toLocaleString()}</span>
                {#if d.hasFrequencies}
                  <span class="rounded border px-1 text-[10px]" style="border-color: var(--wl-border-subtle);">freq</span>
                {/if}
                {#if d.hasDefinitions}
                  <span class="rounded border px-1 text-[10px]" style="border-color: var(--wl-border-subtle);">defs</span>
                {/if}
              </div>
            </div>
          </div>

          <div class="mt-1.5 flex items-center justify-end gap-1">
            <button
              type="button"
              disabled={idx === 0}
              onclick={() => onMove(d.id, -1)}
              class="rounded px-1 py-0.5 disabled:opacity-30"
              style="color: var(--wl-text-muted);"
              aria-label={`Move ${d.name} up`}
              title="Move up"
            >
              ↑
            </button>
            <button
              type="button"
              disabled={idx === dictionaries.length - 1}
              onclick={() => onMove(d.id, 1)}
              class="rounded px-1 py-0.5 disabled:opacity-30"
              style="color: var(--wl-text-muted);"
              aria-label={`Move ${d.name} down`}
              title="Move down"
            >
              ↓
            </button>
            <button
              type="button"
              onclick={() => onBrowseWords(d)}
              class="rounded px-1 py-0.5"
              style="color: var(--wl-text-muted);"
              title="Browse word list"
            >
              List
            </button>
            <button
              type="button"
              onclick={() => onOpenDir(d.id)}
              class="rounded px-1 py-0.5"
              style="color: var(--wl-text-muted);"
              title="Open folder"
            >
              Dir
            </button>
            <button
              type="button"
              onclick={() => onRemove(d.id)}
              class="rounded px-1 py-0.5"
              style="color: var(--wl-danger);"
              aria-label={`Remove ${d.name}`}
              title="Remove from list"
            >
              ×
            </button>
          </div>
        </div>
      {/each}
    {/if}
  </div>

  <div class="border-t px-3 py-1.5 text-xs" style="border-color: var(--wl-border-subtle);">
    <button
      type="button"
      onclick={onAddDirectory}
      class="w-full rounded border py-1 text-center"
      style="border-color: var(--wl-border); color: var(--wl-text-muted);"
    >
      + Add Folder...
    </button>
  </div>
</aside>
