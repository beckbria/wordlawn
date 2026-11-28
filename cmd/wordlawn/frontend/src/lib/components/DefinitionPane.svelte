<script lang="ts">
  import type { LookupResult } from '../types';

  interface Props {
    result: LookupResult | null;
    loading: boolean;
    error: string;
    canBack: boolean;
    canForward: boolean;
    onBack: () => void;
    onForward: () => void;
    onOpenWeb: (word: string, providerId: string) => void;
    onClose: () => void;
  }

  let {
    result,
    loading,
    error,
    canBack,
    canForward,
    onBack,
    onForward,
    onOpenWeb,
    onClose
  }: Props = $props();
</script>

<section
  aria-label="Definitions"
  class="flex h-48 shrink-0 flex-col border-t"
  style="background: var(--wl-surface); border-color: var(--wl-border-subtle); font-family: var(--wl-font-def);"
>
  <div class="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-1.5 text-xs" style="border-color: var(--wl-border-subtle);">
    <div class="flex items-center gap-1.5">
      <button
        type="button"
        disabled={!canBack}
        onclick={onBack}
        class="rounded border px-1.5 py-0.5 disabled:opacity-30"
        style="border-color: var(--wl-border);"
        aria-label="Previous definition"
      >
        ←
      </button>
      <button
        type="button"
        disabled={!canForward}
        onclick={onForward}
        class="rounded border px-1.5 py-0.5 disabled:opacity-30"
        style="border-color: var(--wl-border);"
        aria-label="Next definition"
      >
        →
      </button>
      <strong class="ml-1 text-sm" style="color: var(--wl-text);">
        {result ? result.word : 'Definitions'}
      </strong>
    </div>

    <div class="flex flex-wrap items-center gap-1.5">
      {#if result && result.webLinks.length > 0}
        {#each result.webLinks as link (link.providerId)}
          <button
            type="button"
            onclick={() => onOpenWeb(result.word, link.providerId)}
            class="rounded border px-2 py-0.5"
            style="border-color: var(--wl-border); color: var(--wl-accent);"
          >
            {link.providerName}
          </button>
        {/each}
      {/if}
      <button
        type="button"
        onclick={onClose}
        class="rounded border px-1.5 py-0.5"
        style="border-color: var(--wl-border); color: var(--wl-text-muted);"
        aria-label="Collapse definitions panel"
      >
        ×
      </button>
    </div>
  </div>

  <div class="flex-1 overflow-y-auto px-3 py-2 text-sm space-y-2">
    {#if error}
      <div class="text-xs" style="color: var(--wl-danger);">{error}</div>
    {:else if loading}
      <div class="text-xs" style="color: var(--wl-text-muted);">Loading definitions...</div>
    {:else if !result}
      <div class="text-xs" style="color: var(--wl-text-muted);">
        Click any matched word (or individual word inside a tuple) to inspect local definitions or open web lookups.
      </div>
    {:else if result.definitions.length === 0}
      <div class="text-xs" style="color: var(--wl-text-muted);">
        No local definitions stored for <strong>{result.word}</strong>. Use the web lookup buttons above.
      </div>
    {:else}
      {#each result.definitions as card, i (i)}
        <article class="rounded border p-2" style="background: var(--wl-bg); border-color: var(--wl-border-subtle);">
          <div class="mb-1 flex items-center gap-2 text-xs" style="color: var(--wl-text-muted);">
            <span class="font-semibold" style="color: var(--wl-text);">{card.headword}</span>
            {#if card.qualifier}<span>{card.qualifier}</span>{/if}
            <span class="ml-auto">[{card.dictName}]</span>
          </div>
          <!-- HTML is strictly sanitized by Go pkg/lookup.RenderDefinition -->
          <div class="leading-relaxed">{@html card.html}</div>
        </article>
      {/each}
    {/if}
  </div>
</section>
