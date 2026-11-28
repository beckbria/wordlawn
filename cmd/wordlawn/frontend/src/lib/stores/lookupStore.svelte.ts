import { getBackend } from '../bindings';
import type { LookupResult } from '../types';

export function createLookupStore() {
  let result = $state<LookupResult | null>(null);
  let loading = $state<boolean>(false);
  let error = $state<string>('');
  let history = $state<string[]>([]);
  let historyIdx = $state<number>(-1);

  async function fetchWord(word: string, pushHistory: boolean) {
    const trimmed = word.trim();
    if (!trimmed) return;
    loading = true;
    error = '';
    try {
      result = await getBackend().getDefinitions(trimmed);
      if (pushHistory) {
        history = [...history.slice(0, historyIdx + 1), trimmed];
        historyIdx = history.length - 1;
      }
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loading = false;
    }
  }

  return {
    get result() { return result; },
    get loading() { return loading; },
    get error() { return error; },
    get canBack() { return historyIdx > 0; },
    get canForward() { return historyIdx >= 0 && historyIdx < history.length - 1; },
    async lookup(word: string) {
      await fetchWord(word, true);
    },
    async back() {
      if (historyIdx <= 0) return;
      historyIdx--;
      await fetchWord(history[historyIdx], false);
    },
    async forward() {
      if (historyIdx < 0 || historyIdx >= history.length - 1) return;
      historyIdx++;
      await fetchWord(history[historyIdx], false);
    },
    async openWeb(word: string, providerId: string) {
      try {
        await getBackend().openWebLookup(word, providerId);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    }
  };
}
