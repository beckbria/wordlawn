<script lang="ts">
  import { onMount } from 'svelte';
  import { getBackend, isDesktopWebview } from './lib/bindings';
  import { closeTopModalOnEscape, hasActiveModal } from './lib/actions/modalTrap';
  import { createProfileStore } from './lib/stores/profileStore.svelte';
  import { createDictStore } from './lib/stores/dictStore.svelte';
  import { createSearchStore } from './lib/stores/searchStore.svelte';
  import { createLookupStore } from './lib/stores/lookupStore.svelte';
  import QueryBar from './lib/components/QueryBar.svelte';
  import DictionarySidebar from './lib/components/DictionarySidebar.svelte';
  import VirtualResultPane from './lib/components/VirtualResultPane.svelte';
  import DefinitionPane from './lib/components/DefinitionPane.svelte';
  import SettingsModal from './lib/components/SettingsModal.svelte';
  import DictBuilderModal from './lib/components/DictBuilderModal.svelte';
  import SyntaxReferenceModal from './lib/components/SyntaxReferenceModal.svelte';
  import WordListModal from './lib/components/WordListModal.svelte';
  import AboutModal from './lib/components/AboutModal.svelte';
  import type { DictionaryInfo, LayoutMode } from './lib/types';

  const profileStore = createProfileStore();
  const dictStore = createDictStore();
  const searchStore = createSearchStore();
  const lookupStore = createLookupStore();

  let layoutMode = $state<LayoutMode>('tiled');
  let showSidebar = $state<boolean>(true);
  let showDefs = $state<boolean>(true);
  let showPlan = $state<boolean>(false);
  let buildProgress = $state<string>('');

  let openModal = $state<'settings' | 'builder' | 'cheatsheet' | 'about' | 'wordlist' | null>(null);
  let wordListDict = $state<DictionaryInfo | null>(null);
  let queryInputEl = $state<HTMLInputElement | null>(null);

  let validateTimer: ReturnType<typeof setTimeout> | null = null;
  function scheduleValidate() {
    if (validateTimer) clearTimeout(validateTimer);
    validateTimer = setTimeout(() => {
      void searchStore.validate(profileStore.config.atMacro, profileStore.config.hashMacro);
    }, 120);
  }

  onMount(() => {
    void profileStore.load();
    void dictStore.load();

    const backend = getBackend();
    const unsubs = [
      backend.onEvent('search:batch', (ev) => searchStore.handleBatch(ev)),
      backend.onEvent('search:complete', (ev) => searchStore.handleComplete(ev)),
      backend.onEvent('search:error', (ev) => searchStore.handleError(ev)),
      backend.onEvent('search:cancelled', (ev) => searchStore.handleCancelled(ev)),
      backend.onEvent('dicts:updated', (list) => dictStore.setFromEvent(list)),
      backend.onEvent('build:progress', (msg) => { buildProgress = msg; }),
      backend.onEvent('ui:open-settings', () => { openModal = 'settings'; }),
      backend.onEvent('ui:open-font-settings', () => { openModal = 'settings'; }),
      backend.onEvent('ui:open-about', () => { openModal = 'about'; }),
      backend.onEvent('ui:open-dict-builder', () => { openModal = 'builder'; }),
      backend.onEvent('ui:set-mode', (m) => { searchStore.mode = m; queryInputEl?.focus(); }),
      backend.onEvent('ui:set-layout', (l) => { layoutMode = l; }),
      backend.onEvent('ui:toggle-cheatsheet', () => { openModal = openModal === 'cheatsheet' ? null : 'cheatsheet'; }),
      backend.onEvent('ui:toggle-sidebar', () => { showSidebar = !showSidebar; }),
      backend.onEvent('ui:toggle-definitions', () => { showDefs = !showDefs; }),
      backend.onEvent('ui:toggle-plan', () => { showPlan = !showPlan; }),
      backend.onEvent('ui:focus-query', () => { queryInputEl?.focus(); }),
      backend.onEvent('ui:set-theme', (t) => { void profileStore.setTheme(t); }),
      backend.onEvent('ui:zoom', (z) => { void profileStore.stepZoom(z); })
    ];

    return () => {
      if (validateTimer) clearTimeout(validateTimer);
      for (const fn of unsubs) fn();
    };
  });

  function handleWindowKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      if (hasActiveModal()) {
        e.preventDefault();
        closeTopModalOnEscape();
        return;
      }
      if (searchStore.searching) {
        e.preventDefault();
        void searchStore.cancel();
      }
      return;
    }

    // Native Wails menu accelerators own desktop shortcuts; fallback handles server mode and Vitest.
    if (isDesktopWebview()) return;

    const mod = e.ctrlKey || e.metaKey;
    if (e.key === 'F1') {
      e.preventDefault();
      openModal = openModal === 'cheatsheet' ? null : 'cheatsheet';
    } else if (mod && e.key.toLowerCase() === 'w') {
      e.preventDefault();
      searchStore.mode = 'word';
      queryInputEl?.focus();
    } else if (mod && e.key.toLowerCase() === 'p') {
      e.preventDefault();
      searchStore.mode = 'phrase';
      queryInputEl?.focus();
    } else if (mod && e.key.toLowerCase() === 'f') {
      e.preventDefault();
      queryInputEl?.focus();
    } else if (mod && e.key.toLowerCase() === 'e') {
      e.preventDefault();
      showPlan = !showPlan;
    } else if (mod && e.key.toLowerCase() === 'b' && !e.shiftKey) {
      e.preventDefault();
      showSidebar = !showSidebar;
    } else if (mod && e.key.toLowerCase() === 'd') {
      e.preventDefault();
      showDefs = !showDefs;
    } else if (mod && e.key === '1') {
      e.preventDefault();
      layoutMode = 'tiled';
    } else if (mod && e.key === '2') {
      e.preventDefault();
      layoutMode = 'unified';
    } else if (mod && e.key === ',') {
      e.preventDefault();
      openModal = 'settings';
    } else if (mod && (e.key === '=' || e.key === '+')) {
      e.preventDefault();
      void profileStore.stepZoom('in');
    } else if (mod && e.key === '-') {
      e.preventDefault();
      void profileStore.stepZoom('out');
    } else if (mod && e.key === '0') {
      e.preventDefault();
      void profileStore.stepZoom('reset');
    }
  }

  function moveDict(id: string, delta: -1 | 1) {
    const ids = dictStore.dictionaries.map((d) => d.id);
    const idx = ids.indexOf(id);
    const next = idx + delta;
    if (idx < 0 || next < 0 || next >= ids.length) return;
    [ids[idx], ids[next]] = [ids[next], ids[idx]];
    void dictStore.reorder(ids);
  }

  function toggleCategory(cat: string) {
    const cur = searchStore.entryCategories;
    searchStore.entryCategories = cur.includes(cat) ? cur.filter((c) => c !== cat) : [...cur, cat];
  }

  function handleSelectWord(word: string) {
    showDefs = true;
    void lookupStore.lookup(word);
  }

  const useTiledSingleSlot = $derived(
    layoutMode === 'tiled' && !searchStore.isMultiSlot && dictStore.enabledDictionaries.length > 1
  );
  const modalOpen = $derived(openModal !== null);
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<div
  class="flex h-full flex-col overflow-hidden"
  inert={modalOpen}
  aria-hidden={modalOpen ? 'true' : undefined}
>
  <QueryBar
    query={searchStore.query}
    mode={searchStore.mode}
    sortMode={searchStore.sortMode}
    minLength={searchStore.minLength}
    maxLength={searchStore.maxLength}
    limit={searchStore.limit}
    showBalances={searchStore.showBalances}
    entryCategories={searchStore.entryCategories}
    searching={searchStore.searching}
    validation={searchStore.validation}
    planExplain={searchStore.planExplain}
    {showPlan}
    bind:inputEl={queryInputEl}
    onQueryChange={(q) => {
      searchStore.query = q;
      scheduleValidate();
    }}
    onModeChange={(m) => {
      searchStore.mode = m;
      scheduleValidate();
    }}
    onSortChange={(s) => (searchStore.sortMode = s)}
    onMinLenChange={(n) => { searchStore.minLength = n; scheduleValidate(); }}
    onMaxLenChange={(n) => { searchStore.maxLength = n; scheduleValidate(); }}
    onLimitChange={(n) => (searchStore.limit = n)}
    onToggleBalances={() => (searchStore.showBalances = !searchStore.showBalances)}
    onToggleCategory={toggleCategory}
    onTogglePlan={() => (showPlan = !showPlan)}
    onSearch={() => void searchStore.startSearch(profileStore.config.atMacro, profileStore.config.hashMacro)}
    onCancel={() => void searchStore.cancel()}
    onOpenCheatsheet={() => (openModal = 'cheatsheet')}
    onOpenAbout={() => (openModal = 'about')}
  />

  <div class="flex min-h-0 flex-1 overflow-hidden">
    {#if showSidebar}
      <DictionarySidebar
        dictionaries={dictStore.dictionaries}
        onToggle={(id, en) => void dictStore.setEnabled(id, en)}
        onMove={moveDict}
        onInsertAlias={(al) => {
          searchStore.query = `${searchStore.query}${al}::`;
          queryInputEl?.focus();
          scheduleValidate();
        }}
        onBrowseWords={(d) => {
          wordListDict = d;
          openModal = 'wordlist';
        }}
        onOpenDir={(id) => void dictStore.openDirectory(id)}
        onRemove={(id) => void dictStore.remove(id)}
        onAddFiles={() => void dictStore.browseAddFiles()}
        onAddDirectory={() => void dictStore.browseAddDirectory()}
        onOpenBuilder={() => (openModal = 'builder')}
      />
    {/if}

    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <div class="flex items-center justify-between border-b px-3 py-1 text-xs" style="background: var(--wl-surface-alt); border-color: var(--wl-border-subtle); color: var(--wl-text-muted);">
        <div>
          {#if searchStore.error}
            <span style="color: var(--wl-danger);">{searchStore.error}</span>
          {:else if searchStore.searching}
            <span>Searching... ({searchStore.totalMatches.toLocaleString()} matches)</span>
          {:else}
            <span>
              {searchStore.totalMatches.toLocaleString()} matches
              {#if searchStore.elapsedMs > 0}
                in {searchStore.elapsedMs.toFixed(1)} ms ({searchStore.wordsScanned.toLocaleString()} scanned)
              {/if}
            </span>
          {/if}
        </div>
        <div class="flex items-center gap-2">
          {#if !searchStore.isMultiSlot}
            <button
              type="button"
              onclick={() => (layoutMode = 'tiled')}
              class="rounded px-1.5 py-0.5"
              style={layoutMode === 'tiled' ? 'background: var(--wl-badge-bg); color: var(--wl-badge-text);' : ''}
            >
              Tiled
            </button>
            <button
              type="button"
              onclick={() => (layoutMode = 'unified')}
              class="rounded px-1.5 py-0.5"
              style={layoutMode === 'unified' ? 'background: var(--wl-badge-bg); color: var(--wl-badge-text);' : ''}
            >
              Unified
            </button>
          {/if}
          <button type="button" onclick={() => (openModal = 'settings')} class="hover:underline">
            Settings
          </button>
        </div>
      </div>

      <main class="min-h-0 flex-1 overflow-hidden p-2">
        {#if useTiledSingleSlot}
          <div class="grid h-full gap-2" style="grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));">
            {#each dictStore.enabledDictionaries as d (d.id)}
              <VirtualResultPane
                title={d.name}
                paneId={`pane-${d.id}`}
                items={searchStore.byDict.get(d.name) ?? []}
                count={searchStore.dictMatchCounts[d.name] ?? 0}
                onSelectWord={handleSelectWord}
              />
            {/each}
          </div>
        {:else}
          <VirtualResultPane
            title={searchStore.isMultiSlot ? 'Relational Tuple Results' : 'Unified Results'}
            paneId="pane-unified"
            items={searchStore.allResults}
            count={searchStore.totalMatches}
            showDictTag={!searchStore.isMultiSlot}
            onSelectWord={handleSelectWord}
          />
        {/if}
      </main>

      {#if showDefs}
        <DefinitionPane
          result={lookupStore.result}
          loading={lookupStore.loading}
          error={lookupStore.error}
          canBack={lookupStore.canBack}
          canForward={lookupStore.canForward}
          onBack={() => void lookupStore.back()}
          onForward={() => void lookupStore.forward()}
          onOpenWeb={(w, pid) => void lookupStore.openWeb(w, pid)}
          onClose={() => (showDefs = false)}
        />
      {/if}
    </div>
  </div>
</div>

{#if openModal === 'settings'}
  <SettingsModal
    config={profileStore.config}
    error={profileStore.error}
    onSave={(patch) => profileStore.update(patch)}
    onReset={() => profileStore.reset(false)}
    onClose={() => (openModal = null)}
  />
{:else if openModal === 'builder'}
  <DictBuilderModal progress={buildProgress} onClose={() => (openModal = null)} />
{:else if openModal === 'cheatsheet'}
  <SyntaxReferenceModal
    onUseExample={(q) => {
      searchStore.query = q;
      scheduleValidate();
      queryInputEl?.focus();
    }}
    onClose={() => (openModal = null)}
  />
{:else if openModal === 'wordlist' && wordListDict}
  <WordListModal
    dict={wordListDict}
    onSelectWord={handleSelectWord}
    onClose={() => (openModal = null)}
  />
{:else if openModal === 'about'}
  <AboutModal onClose={() => (openModal = null)} />
{/if}
