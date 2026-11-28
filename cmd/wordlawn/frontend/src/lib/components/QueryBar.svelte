<script lang="ts">
  import type { SearchMode, SortMode, ValidationResult } from '../types';

  interface Props {
    query: string;
    mode: SearchMode;
    sortMode: SortMode;
    minLength: number;
    maxLength: number;
    limit: number;
    showBalances: boolean;
    entryCategories: string[];
    searching: boolean;
    validation: ValidationResult | null;
    planExplain: string;
    showPlan: boolean;
    inputEl?: HTMLInputElement | null;
    onQueryChange: (q: string) => void;
    onModeChange: (m: SearchMode) => void;
    onSortChange: (s: SortMode) => void;
    onMinLenChange: (n: number) => void;
    onMaxLenChange: (n: number) => void;
    onLimitChange: (n: number) => void;
    onToggleBalances: () => void;
    onToggleCategory: (cat: string) => void;
    onTogglePlan: () => void;
    onSearch: () => void;
    onCancel: () => void;
    onOpenCheatsheet: () => void;
    onOpenAbout?: () => void;
  }

  let {
    query,
    mode,
    sortMode,
    minLength,
    maxLength,
    limit,
    showBalances,
    entryCategories,
    searching,
    validation,
    planExplain,
    showPlan,
    inputEl = $bindable(null),
    onQueryChange,
    onModeChange,
    onSortChange,
    onMinLenChange,
    onMaxLenChange,
    onLimitChange,
    onToggleBalances,
    onToggleCategory,
    onTogglePlan,
    onSearch,
    onCancel,
    onOpenCheatsheet,
    onOpenAbout
  }: Props = $props();

  const categories = [
    { id: 'lowercase', label: 'abc', title: 'Lowercase words' },
    { id: 'capitalized', label: 'Abc', title: 'Capitalized / proper nouns' },
    { id: 'punctuated', label: 'a-b', title: 'Punctuated words' },
    { id: 'phrase', label: 'a b', title: 'Multi-word phrases' }
  ];

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      onSearch();
    }
  }
</script>

<header class="border-b px-3 py-2" style="background: var(--wl-surface); border-color: var(--wl-border-subtle);">
  <div class="flex flex-wrap items-center gap-2">
    <button
      type="button"
      onclick={() => onOpenAbout?.()}
      data-testid="app-brand-btn"
      title="About Wordlawn"
      aria-label="About Wordlawn"
      class="mr-1 flex cursor-pointer items-center gap-2 rounded-md px-1.5 py-0.5 text-left transition select-none hover:opacity-85"
      style="color: var(--wl-text);"
    >
      <img
        src="/icon.png"
        alt="Wordlawn logo"
        data-testid="app-logo"
        class="h-7 w-7 object-contain"
      />
      <span class="text-sm font-semibold tracking-wide">Wordlawn</span>
    </button>

    <div class="inline-flex rounded border p-0.5 text-xs" style="border-color: var(--wl-border);" role="group" aria-label="Search mode">
      <button
        type="button"
        class="rounded px-2 py-1 font-medium transition-colors"
        style={mode === 'word' ? 'background: var(--wl-accent); color: var(--wl-accent-fg);' : 'color: var(--wl-text-muted);'}
        aria-pressed={mode === 'word'}
        onclick={() => onModeChange('word')}
      >
        Word / Relational
      </button>
      <button
        type="button"
        class="rounded px-2 py-1 font-medium transition-colors"
        style={mode === 'phrase' ? 'background: var(--wl-accent); color: var(--wl-accent-fg);' : 'color: var(--wl-text-muted);'}
        aria-pressed={mode === 'phrase'}
        onclick={() => onModeChange('phrase')}
      >
        Phrase ($phrase)
      </button>
    </div>

    <div class="relative flex flex-1 min-w-[240px] items-center">
      <label class="sr-only" for="wordlawn-query-input">Query pattern</label>
      <input
        id="wordlawn-query-input"
        bind:this={inputEl}
        type="text"
        value={query}
        oninput={(e) => onQueryChange((e.currentTarget as HTMLInputElement).value)}
        onkeydown={handleKeydown}
        placeholder="e.g. X, upX   |   X, p<X> & !pX   |   states::X, core::<1X>"
        spellcheck="false"
        autocomplete="off"
        class="w-full rounded border px-3 py-1.5 text-sm"
        style="background: var(--wl-bg); color: var(--wl-text); border-color: {validation && !validation.valid ? 'var(--wl-danger)' : 'var(--wl-border)'}; font-family: var(--wl-font-pattern);"
      />
    </div>

    {#if searching}
      <button
        type="button"
        onclick={onCancel}
        class="rounded border px-3 py-1.5 text-xs font-semibold"
        style="border-color: var(--wl-danger); color: var(--wl-danger);"
      >
        Cancel (Esc)
      </button>
    {:else}
      <button
        type="button"
        onclick={onSearch}
        disabled={!!(validation && !validation.valid) || !query.trim()}
        class="rounded px-3 py-1.5 text-xs font-semibold disabled:opacity-40"
        style="background: var(--wl-accent); color: var(--wl-accent-fg);"
      >
        Search
      </button>
    {/if}

    <button
      type="button"
      onclick={onTogglePlan}
      class="rounded border px-2 py-1.5 text-xs"
      style="border-color: var(--wl-border); color: var(--wl-text);"
      aria-pressed={showPlan}
      title="Toggle Query Plan (Ctrl+E)"
    >
      Plan
    </button>

    <button
      type="button"
      onclick={onOpenCheatsheet}
      class="rounded border px-2 py-1.5 text-xs"
      style="border-color: var(--wl-border); color: var(--wl-text);"
      title="Pattern Syntax Reference (F1)"
    >
      ?
    </button>
  </div>

  <div class="mt-2 flex flex-wrap items-center gap-3 text-xs" style="color: var(--wl-text-muted);">
    <label class="flex items-center gap-1">
      <span>Len</span>
      <input
        type="number"
        min="1"
        max="64"
        value={minLength}
        onchange={(e) => onMinLenChange(Number((e.currentTarget as HTMLInputElement).value) || 1)}
        class="w-12 rounded border px-1.5 py-0.5 text-center"
        style="background: var(--wl-bg); color: var(--wl-text); border-color: var(--wl-border);"
        aria-label="Minimum length"
      />
      <span>–</span>
      <input
        type="number"
        min="1"
        max="64"
        value={maxLength}
        onchange={(e) => onMaxLenChange(Number((e.currentTarget as HTMLInputElement).value) || 64)}
        class="w-12 rounded border px-1.5 py-0.5 text-center"
        style="background: var(--wl-bg); color: var(--wl-text); border-color: var(--wl-border);"
        aria-label="Maximum length"
      />
    </label>

    <div class="flex items-center gap-1" role="group" aria-label="Entry categories">
      {#each categories as cat (cat.id)}
        {@const active = entryCategories.includes(cat.id)}
        <button
          type="button"
          title={cat.title}
          aria-pressed={active}
          onclick={() => onToggleCategory(cat.id)}
          class="rounded border px-1.5 py-0.5 font-mono"
          style={active
            ? 'background: var(--wl-badge-bg); color: var(--wl-badge-text); border-color: var(--wl-accent);'
            : 'border-color: var(--wl-border-subtle); color: var(--wl-text-muted);'}
        >
          {cat.label}
        </button>
      {/each}
    </div>

    <label class="flex items-center gap-1">
      <span>Sort</span>
      <select
        value={sortMode}
        onchange={(e) => onSortChange((e.currentTarget as HTMLSelectElement).value as SortMode)}
        class="rounded border px-1.5 py-0.5"
        style="background: var(--wl-bg); color: var(--wl-text); border-color: var(--wl-border);"
      >
        <option value="freq">Frequency</option>
        <option value="smart">Smart Balance</option>
        <option value="alpha">A → Z</option>
        <option value="alpha-desc">Z → A</option>
        <option value="len">Length ↑</option>
        <option value="len-desc">Length ↓</option>
        <option value="dict">Dict Order</option>
      </select>
    </label>

    <label class="flex items-center gap-1">
      <span>Limit</span>
      <input
        type="number"
        min="0"
        max="100000"
        step="500"
        value={limit}
        onchange={(e) => onLimitChange(Math.max(0, Number((e.currentTarget as HTMLInputElement).value) || 0))}
        class="w-16 rounded border px-1.5 py-0.5 text-center"
        style="background: var(--wl-bg); color: var(--wl-text); border-color: var(--wl-border);"
        aria-label="Result limit"
      />
    </label>

    <label class="flex items-center gap-1 cursor-pointer">
      <input type="checkbox" checked={showBalances} onchange={onToggleBalances} />
      <span>Balances</span>
    </label>

    {#if validation}
      <div class="ml-auto flex flex-wrap items-center gap-2" aria-live="polite">
        {#if validation.valid}
          <span style="color: var(--wl-success);">
            {validation.slotCount} {validation.slotCount === 1 ? 'slot' : 'slots'}
          </span>
          {#if validation.vars}
            {#each validation.vars as v (v.name)}
              <span
                class="rounded px-1.5 py-0.5 font-mono"
                style="background: var(--wl-badge-bg); color: var(--wl-badge-text);"
              >
                {v.name}:{v.minLen === v.maxLen ? v.minLen : `${v.minLen}..${v.maxLen}`}
              </span>
            {/each}
          {/if}
        {:else}
          <span style="color: var(--wl-danger);">
            {validation.message}{#if validation.hint} — {validation.hint}{/if}
          </span>
        {/if}
      </div>
    {/if}
  </div>

  {#if showPlan && planExplain}
    <div
      class="mt-2 rounded border px-2.5 py-1.5 font-mono text-xs"
      style="background: var(--wl-bg); border-color: var(--wl-border-subtle); color: var(--wl-badge-text);"
    >
      <span class="font-semibold" style="color: var(--wl-text-muted);">Plan: </span>{planExplain}
    </div>
  {/if}
</header>
