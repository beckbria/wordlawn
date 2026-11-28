<script lang="ts">
  import { createVirtualizer } from '@tanstack/svelte-virtual';
  import type { ResultTuple } from '../types';

  interface Props {
    title: string;
    items: ResultTuple[];
    count: number;
    paneId: string;
    showDictTag?: boolean;
    onSelectWord: (word: string) => void;
  }

  let { title, items, count, paneId, showDictTag = false, onSelectWord }: Props = $props();

  let scrollEl = $state<HTMLDivElement | null>(null);
  let activeIndex = $state<number>(-1);
  let copied = $state<boolean>(false);

  const virtualizer = $derived(
    createVirtualizer({
      count,
      getScrollElement: () => scrollEl,
      estimateSize: () => 30,
      overscan: 12
    })
  );

  function formatTuplePlain(r: ResultTuple): string {
    const words = r.slots.map((s) => s.word).join(' / ');
    const bal = r.balance ? ` ${r.balance}` : '';
    const binds =
      r.bindings && r.bindings.length > 0
        ? ` [${r.bindings.map((b) => `${b.name}=${b.value}`).join(', ')}]`
        : '';
    return `${words}${bal}${binds}`;
  }

  function selectRow(idx: number) {
    if (idx < 0 || idx >= count) return;
    activeIndex = idx;
    const row = items[idx];
    if (row && row.slots.length > 0) {
      onSelectWord(row.slots[0].word);
    }
    $virtualizer.scrollToIndex(idx, { align: 'auto' });
  }

  function handleKeydown(e: KeyboardEvent) {
    if (count === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      selectRow(Math.min(count - 1, activeIndex + 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      selectRow(Math.max(0, activeIndex <= 0 ? 0 : activeIndex - 1));
    } else if (e.key === 'Home') {
      e.preventDefault();
      selectRow(0);
    } else if (e.key === 'End') {
      e.preventDefault();
      selectRow(count - 1);
    } else if (e.key === 'PageDown') {
      e.preventDefault();
      selectRow(Math.min(count - 1, Math.max(0, activeIndex) + 15));
    } else if (e.key === 'PageUp') {
      e.preventDefault();
      selectRow(Math.max(0, activeIndex - 15));
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'c') {
      if (activeIndex >= 0 && activeIndex < count) {
        e.preventDefault();
        void copyText(formatTuplePlain(items[activeIndex]));
      }
    }
  }

  async function copyText(text: string) {
    try {
      await navigator.clipboard.writeText(text);
      copied = true;
      setTimeout(() => {
        copied = false;
      }, 1200);
    } catch {
      // Clipboard unavailable in restricted browser context.
    }
  }

  async function copyAll() {
    const lines: string[] = [];
    for (let i = 0; i < count; i++) {
      lines.push(formatTuplePlain(items[i]));
    }
    await copyText(lines.join('\n'));
  }
</script>

<section
  class="flex h-full min-w-0 flex-col rounded border"
  style="background: var(--wl-surface); border-color: var(--wl-border-subtle);"
>
  <div class="flex items-center justify-between border-b px-3 py-1.5 text-xs" style="border-color: var(--wl-border-subtle);">
    <span class="truncate font-semibold" style="color: var(--wl-text);">
      {title}
      <span class="ml-1 font-normal" style="color: var(--wl-text-muted);">({count.toLocaleString()})</span>
    </span>
    <button
      type="button"
      disabled={count === 0}
      onclick={copyAll}
      class="rounded border px-2 py-0.5 disabled:opacity-40"
      style="border-color: var(--wl-border); color: var(--wl-text);"
    >
      {copied ? 'Copied' : 'Copy'}
    </button>
  </div>

  <div
    bind:this={scrollEl}
    role="listbox"
    tabindex="0"
    aria-label={title}
    aria-activedescendant={activeIndex >= 0 ? `${paneId}-opt-${activeIndex}` : undefined}
    onkeydown={handleKeydown}
    class="relative flex-1 overflow-y-auto px-1 py-1"
    style="font-family: var(--wl-font-result);"
  >
    {#if count === 0}
      <div class="p-4 text-center text-xs" style="color: var(--wl-text-muted);">
        No matches yet.
      </div>
    {:else}
      <div style="height: {$virtualizer.getTotalSize()}px; width: 100%; position: relative;">
        {#each $virtualizer.getVirtualItems() as vRow (vRow.key)}
          {@const row = items[vRow.index]}
          {#if row}
            {@const isSelected = activeIndex === vRow.index}
            <div
              id={`${paneId}-opt-${vRow.index}`}
              role="option"
              tabindex="-1"
              aria-selected={isSelected}
              aria-posinset={vRow.index + 1}
              aria-setsize={count}
              onclick={() => selectRow(vRow.index)}
              onkeydown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  selectRow(vRow.index);
                }
              }}
              class="absolute left-0 top-0 flex w-full cursor-pointer items-center gap-1.5 rounded px-2 text-sm"
              style="height: {vRow.size}px; transform: translateY({vRow.start}px); {isSelected ? 'background: var(--wl-badge-bg); color: var(--wl-badge-text);' : 'color: var(--wl-text);'}"
            >
              {#each row.slots as slot, sIdx (sIdx)}
                {#if sIdx > 0}
                  <span style="color: var(--wl-text-muted);">/</span>
                {/if}
                <button
                  type="button"
                  tabindex="-1"
                  onclick={(e) => {
                    e.stopPropagation();
                    activeIndex = vRow.index;
                    onSelectWord(slot.word);
                  }}
                  class="hover:underline text-left"
                >
                  {slot.word}
                </button>
                {#if slot.annotation}
                  <span class="text-xs italic" style="color: var(--wl-text-muted);">{slot.annotation}</span>
                {/if}
              {/each}

              {#if row.balance}
                <span class="rounded px-1 text-xs" style="background: var(--wl-surface-alt); color: var(--wl-accent);">
                  {row.balance}
                </span>
              {/if}

              {#if row.bindings && row.bindings.length > 0}
                <span class="rounded px-1.5 text-xs" style="background: var(--wl-badge-bg); color: var(--wl-badge-text);">
                  [{row.bindings.map((b) => `${b.name}=${b.value}`).join(', ')}]
                </span>
              {/if}

              {#if showDictTag && row.slots.length === 1}
                <span class="ml-auto text-xs" style="color: var(--wl-text-muted);">[{row.slots[0].dictName}]</span>
              {/if}
            </div>
          {/if}
        {/each}
      </div>
    {/if}
  </div>
</section>
