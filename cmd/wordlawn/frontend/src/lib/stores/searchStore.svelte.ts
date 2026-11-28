import { getBackend } from '../bindings';
import type {
  ResultTuple,
  SearchBatchEvent,
  SearchCancelledEvent,
  SearchCompleteEvent,
  SearchErrorEvent,
  SearchMode,
  SortMode,
  ValidationResult
} from '../types';

export function createSearchStore() {
  let query = $state<string>('');
  let mode = $state<SearchMode>('word');
  let sortMode = $state<SortMode>('freq');
  let minLength = $state<number>(1);
  let maxLength = $state<number>(64);
  let limit = $state<number>(5000);
  let showBalances = $state<boolean>(true);
  let exclusiveDigitVars = $state<boolean>(false);
  let entryCategories = $state<string[]>(['lowercase', 'capitalized', 'punctuated']);

  let validation = $state<ValidationResult | null>(null);
  let searching = $state<boolean>(false);
  let error = $state<string>('');
  let planExplain = $state<string>('');
  let isMultiSlot = $state<boolean>(false);
  let elapsedMs = $state<number>(0);
  let wordsScanned = $state<number>(0);

  // Large virtualized backing arrays use $state.raw + in-place push driven by frame-coalesced counts.
  let allResults = $state.raw<ResultTuple[]>([]);
  let byDict = $state.raw<Map<string, ResultTuple[]>>(new Map());
  let totalMatches = $state<number>(0);
  let dictMatchCounts = $state<Record<string, number>>({});

  let nextSearchId = 1;
  let activeSearchId = 0;
  let rafScheduled = false;

  function flushCounts() {
    rafScheduled = false;
    totalMatches = allResults.length;
    const nextCounts: Record<string, number> = {};
    for (const [dictName, list] of byDict.entries()) {
      nextCounts[dictName] = list.length;
    }
    dictMatchCounts = nextCounts;
  }

  function scheduleCountFlush() {
    if (rafScheduled) return;
    rafScheduled = true;
    if (typeof requestAnimationFrame === 'function') {
      requestAnimationFrame(flushCounts);
    } else {
      flushCounts();
    }
  }

  return {
    get query() { return query; },
    set query(v: string) { query = v; },
    get mode() { return mode; },
    set mode(v: SearchMode) { mode = v; },
    get sortMode() { return sortMode; },
    set sortMode(v: SortMode) { sortMode = v; },
    get minLength() { return minLength; },
    set minLength(v: number) { minLength = v; },
    get maxLength() { return maxLength; },
    set maxLength(v: number) { maxLength = v; },
    get limit() { return limit; },
    set limit(v: number) { limit = v; },
    get showBalances() { return showBalances; },
    set showBalances(v: boolean) { showBalances = v; },
    get exclusiveDigitVars() { return exclusiveDigitVars; },
    set exclusiveDigitVars(v: boolean) { exclusiveDigitVars = v; },
    get entryCategories() { return entryCategories; },
    set entryCategories(v: string[]) { entryCategories = v; },

    get validation() { return validation; },
    get searching() { return searching; },
    get error() { return error; },
    get planExplain() { return planExplain; },
    get isMultiSlot() { return isMultiSlot; },
    get elapsedMs() { return elapsedMs; },
    get wordsScanned() { return wordsScanned; },
    get allResults() { return allResults; },
    get byDict() { return byDict; },
    get totalMatches() { return totalMatches; },
    get dictMatchCounts() { return dictMatchCounts; },

    async validate(atMacro: string, hashMacro: string) {
      if (!query.trim()) {
        validation = null;
        return;
      }
      try {
        validation = await getBackend().validateQuery({
          query,
          phraseMode: mode === 'phrase',
          minLength,
          maxLength,
          atMacro,
          hashMacro
        });
        if (validation.planExplain) {
          planExplain = validation.planExplain;
        }
      } catch (e) {
        validation = {
          valid: false,
          message: e instanceof Error ? e.message : String(e),
          errorStart: 0,
          errorEnd: query.length,
          slotCount: 0,
          isMultiSlot: false
        };
      }
    },

    async startSearch(atMacro: string, hashMacro: string) {
      const trimmed = query.trim();
      if (!trimmed) return;
      const sid = nextSearchId++;
      activeSearchId = sid;
      allResults = [];
      byDict = new Map();
      totalMatches = 0;
      dictMatchCounts = {};
      error = '';
      elapsedMs = 0;
      wordsScanned = 0;
      searching = true;

      try {
        await getBackend().startSearch({
          searchId: sid,
          query: trimmed,
          phraseMode: mode === 'phrase',
          minLength,
          maxLength,
          atMacro,
          hashMacro,
          exclusiveDigitVars,
          showBalances,
          entryCategories: [...entryCategories],
          sortMode,
          limit
        });
      } catch (e) {
        if (activeSearchId === sid) {
          searching = false;
          error = e instanceof Error ? e.message : String(e);
        }
      }
    },

    async cancel() {
      if (!searching || activeSearchId === 0) return;
      try {
        await getBackend().cancelSearch(activeSearchId);
      } catch {
        // Ignore cancellation RPC errors.
      }
      searching = false;
    },

    handleBatch(ev: SearchBatchEvent) {
      if (ev.searchId !== activeSearchId) return;
      for (let i = 0; i < ev.results.length; i++) {
        const r = ev.results[i];
        allResults.push(r);
        if (r.slots.length === 1) {
          const dn = r.slots[0].dictName;
          let list = byDict.get(dn);
          if (!list) {
            list = [];
            byDict.set(dn, list);
          }
          list.push(r);
        }
      }
      wordsScanned = ev.progress.wordsScanned;
      scheduleCountFlush();
    },

    handleComplete(ev: SearchCompleteEvent) {
      if (ev.searchId !== activeSearchId) return;
      searching = false;
      elapsedMs = ev.elapsedMs;
      wordsScanned = ev.wordsScanned;
      planExplain = ev.planExplain;
      isMultiSlot = ev.isMultiSlot;
      flushCounts();
    },

    handleError(ev: SearchErrorEvent) {
      if (ev.searchId !== activeSearchId) return;
      searching = false;
      error = ev.message;
    },

    handleCancelled(ev: SearchCancelledEvent) {
      if (ev.searchId !== activeSearchId) return;
      searching = false;
      flushCounts();
    }
  };
}
