<script lang="ts">
  import { getBackend } from '../bindings';
  import { modalTrap } from '../actions/modalTrap';
  import type { DictionaryInfo, WordListPage } from '../types';

  interface Props {
    dict: DictionaryInfo;
    onSelectWord: (word: string) => void;
    onClose: () => void;
  }

  let { dict, onSelectWord, onClose }: Props = $props();

  let prefix = $state('');
  let offset = $state(0);
  let page = $state<WordListPage | null>(null);
  let loading = $state(false);
  const pageSize = 100;

  async function loadPage() {
    loading = true;
    try {
      page = await getBackend().getDictionaryWords({
        dictId: dict.id,
        prefix,
        offset,
        limit: pageSize
      });
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void dict.id;
    void prefix;
    void offset;
    void loadPage();
  });
</script>

<div
  use:modalTrap={{ onClose }}
  role="dialog"
  aria-modal="true"
  aria-labelledby="wordlist-modal-title"
  class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4"
>
  <div
    class="flex h-[75vh] w-full max-w-md flex-col rounded-lg border shadow-xl"
    style="background: var(--wl-surface); border-color: var(--wl-border); color: var(--wl-text);"
  >
    <div class="flex items-center justify-between border-b px-4 py-3" style="border-color: var(--wl-border-subtle);">
      <h2 id="wordlist-modal-title" class="text-sm font-semibold">{dict.name} — Word List</h2>
      <button type="button" onclick={onClose} class="rounded px-2 py-0.5 text-sm" aria-label="Close word list">×</button>
    </div>

    <div class="border-b px-4 py-2" style="border-color: var(--wl-border-subtle);">
      <input
        data-autofocus
        type="text"
        value={prefix}
        oninput={(e) => {
          prefix = (e.currentTarget as HTMLInputElement).value;
          offset = 0;
        }}
        placeholder="Filter by prefix..."
        class="w-full rounded border px-2 py-1 text-xs font-mono"
        style="background: var(--wl-bg); border-color: var(--wl-border);"
      />
    </div>

    <div class="flex-1 overflow-y-auto px-3 py-2 font-mono text-xs">
      {#if loading && !page}
        <div style="color: var(--wl-text-muted);">Loading...</div>
      {:else if page && page.words.length > 0}
        {#each page.words as w (w)}
          <button
            type="button"
            onclick={() => {
              onSelectWord(w);
              onClose();
            }}
            class="block w-full rounded px-2 py-0.5 text-left hover:underline"
          >
            {w}
          </button>
        {/each}
      {:else}
        <div style="color: var(--wl-text-muted);">No matching words.</div>
      {/if}
    </div>

    <div class="flex items-center justify-between border-t px-4 py-2 text-xs" style="border-color: var(--wl-border-subtle); color: var(--wl-text-muted);">
      <span>{page ? `${page.total.toLocaleString()} entries` : ''}</span>
      <div class="flex gap-2">
        <button
          type="button"
          disabled={offset === 0}
          onclick={() => (offset = Math.max(0, offset - pageSize))}
          class="rounded border px-2 py-0.5 disabled:opacity-40"
          style="border-color: var(--wl-border);"
        >
          Prev
        </button>
        <button
          type="button"
          disabled={!page || offset + pageSize >= page.total}
          onclick={() => (offset += pageSize)}
          class="rounded border px-2 py-0.5 disabled:opacity-40"
          style="border-color: var(--wl-border);"
        >
          Next
        </button>
      </div>
    </div>
  </div>
</div>
