import { describe, expect, it, vi, beforeEach } from 'vitest';
import { sanitizeFontFamily } from './fonts';
import { setBackendForTesting, type WordlawnBackend } from './bindings';
import { createSearchStore } from './stores/searchStore.svelte';
import { createProfileStore } from './stores/profileStore.svelte';

function makeMockBackend(): WordlawnBackend {
  let currentCfg = {
    configVersion: '0.1.0',
    theme: 'dark' as const,
    uiZoom: 100,
    fonts: { uiFont: '', patternFont: '', resultFont: '', defFont: '', baseSize: 14 },
    atMacro: '[aeiou]',
    hashMacro: '[^aeiou]',
    defaultWebProvider: 'onelook',
    webProviders: [],
    dictSearchPaths: [],
    dictionaries: []
  };
  return {
    listDictionaries: vi.fn().mockResolvedValue([]),
    setEnabled: vi.fn().mockResolvedValue([]),
    setAlias: vi.fn().mockResolvedValue([]),
    reorderDictionaries: vi.fn().mockResolvedValue([]),
    browseAndAddDictionaries: vi.fn().mockResolvedValue([]),
    browseAndAddDirectory: vi.fn().mockResolvedValue([]),
    removeDictionary: vi.fn().mockResolvedValue([]),
    openDictionaryDirectory: vi.fn().mockResolvedValue(undefined),
    getDictionaryWords: vi.fn().mockResolvedValue({ dictName: 'core', total: 0, offset: 0, words: [] }),
    browseInputDictionarySource: vi.fn().mockResolvedValue(''),
    browseFrequencyFile: vi.fn().mockResolvedValue(''),
    browseSaveWLDFile: vi.fn().mockResolvedValue(''),
    buildDictionary: vi.fn().mockResolvedValue({ outputPath: '', wordCount: 0, fileSize: 0, hasFrequencies: false, hasDefinitions: false }),
    validateQuery: vi.fn().mockResolvedValue({ valid: true, message: 'OK', errorStart: 0, errorEnd: 0, slotCount: 2, isMultiSlot: true, planExplain: 'JoinPlan' }),
    startSearch: vi.fn().mockResolvedValue(1),
    cancelSearch: vi.fn().mockResolvedValue(true),
    getDefinitions: vi.fn().mockResolvedValue({ word: 'pastry', definitions: [], webLinks: [] }),
    openWebLookup: vi.fn().mockResolvedValue('https://www.onelook.com/?w=pastry'),
    openExternalURL: vi.fn().mockResolvedValue(undefined),
    getConfig: vi.fn().mockImplementation(async () => ({ ...currentCfg })),
    updateConfig: vi.fn().mockImplementation(async (patch) => {
      currentCfg = { ...currentCfg, ...patch };
      return { ...currentCfg };
    }),
    resetConfig: vi.fn(),
    onEvent: vi.fn().mockReturnValue(() => {})
  };
}

describe('fonts sanitizer', () => {
  it('strips CSS breakout characters', () => {
    expect(sanitizeFontFamily('Fira Code; background: url(evil)', 'monospace')).toBe(
      'Fira Code background: urlevil'
    );
    expect(sanitizeFontFamily(' ;{}()\\"\' ', 'monospace')).toBe('monospace');
  });
});

describe('searchStore streaming and searchId correlation', () => {
  beforeEach(() => {
    setBackendForTesting(makeMockBackend());
  });

  it('ignores stale searchId events and updates counts on completion', async () => {
    const store = createSearchStore();
    store.query = 'X, p<X> & !pX';
    await store.startSearch('[aeiou]', '[^aeiou]');

    // Stale event from another searchId is ignored.
    store.handleBatch({
      searchId: 999,
      results: [{ slots: [{ word: 'stale', dictName: 'core', dictIndex: 0, wordId: 1, logFreq: 1, canonLen: 5, hasDefinition: false }], jointScore: 1 }],
      progress: { wordsScanned: 1, totalFound: 1 }
    });
    expect(store.allResults.length).toBe(0);

    // Matching searchId appends in place and finalizes count.
    store.handleBatch({
      searchId: 1,
      results: [{
        slots: [
          { word: 'stray', dictName: 'core', dictIndex: 0, wordId: 1, logFreq: 50000, canonLen: 5, hasDefinition: false },
          { word: 'pastry', dictName: 'core', dictIndex: 0, wordId: 2, logFreq: 52000, canonLen: 6, hasDefinition: true }
        ],
        jointScore: 102000
      }],
      progress: { wordsScanned: 100, totalFound: 1 }
    });
    store.handleComplete({
      searchId: 1,
      totalMatches: 1,
      wordsScanned: 100,
      elapsedMs: 1.5,
      planExplain: 'JoinPlan[S2:PrefixAnagProbe]',
      isMultiSlot: true,
      activeDicts: []
    });

    expect(store.searching).toBe(false);
    expect(store.totalMatches).toBe(1);
    expect(store.isMultiSlot).toBe(true);
    expect(store.allResults[0].slots[1].word).toBe('pastry');
  });
});

describe('profileStore theme and zoom sync', () => {
  beforeEach(() => {
    setBackendForTesting(makeMockBackend());
    window.localStorage.clear();
  });

  it('persists theme and clamped zoom into wordlawn:boot localStorage', async () => {
    const store = createProfileStore();
    await store.load();
    await store.setTheme('light');
    await store.stepZoom('in');
    const cached = JSON.parse(window.localStorage.getItem('wordlawn:boot') || '{}');
    expect(cached.theme).toBe('light');
    expect(cached.uiZoom).toBe(110);
    expect(document.documentElement.dataset.theme).toBe('light');
  });
});
