import { render, fireEvent, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi, beforeEach } from 'vitest';
import App from './App.svelte';
import { setBackendForTesting, type WailsEventMap, type WordlawnBackend } from './lib/bindings';

describe('App workspace integration', () => {
  let handlers: Map<string, (data: unknown) => void>;
  let mock: WordlawnBackend;

  beforeEach(() => {
    handlers = new Map();
    mock = {
      listDictionaries: vi.fn().mockResolvedValue([
        {
          id: 'dict-1',
          path: '/tmp/core.wld',
          name: 'Core English',
          alias: 'core',
          description: 'Core',
          fileSize: 1024,
          wordCount: 67057,
          maxWordLength: 23,
          hasFrequencies: true,
          hasDefinitions: true,
          enabled: true
        }
      ]),
      setEnabled: vi.fn().mockResolvedValue([]),
      setAlias: vi.fn().mockResolvedValue([]),
      reorderDictionaries: vi.fn().mockResolvedValue([]),
      browseAndAddDictionaries: vi.fn().mockResolvedValue([]),
      browseAndAddDirectory: vi.fn().mockResolvedValue([]),
      removeDictionary: vi.fn().mockResolvedValue([]),
      openDictionaryDirectory: vi.fn().mockResolvedValue(undefined),
      getDictionaryWords: vi.fn().mockResolvedValue({ dictName: 'Core English', total: 0, offset: 0, words: [] }),
      browseInputDictionarySource: vi.fn().mockResolvedValue(''),
      browseFrequencyFile: vi.fn().mockResolvedValue(''),
      browseSaveWLDFile: vi.fn().mockResolvedValue(''),
      buildDictionary: vi.fn().mockResolvedValue({ outputPath: '', wordCount: 0, fileSize: 0, hasFrequencies: false, hasDefinitions: false }),
      validateQuery: vi.fn().mockResolvedValue({
        valid: true,
        message: 'Query is valid',
        errorStart: 0,
        errorEnd: 0,
        slotCount: 2,
        isMultiSlot: true,
        planExplain: 'JoinPlan[S2:PrefixAnagProbe -> S1:ExactProbe]',
        vars: [{ name: 'X', minLen: 1, maxLen: 22 }]
      }),
      startSearch: vi.fn().mockImplementation(async (req) => {
        const batchFn = handlers.get('search:batch');
        const completeFn = handlers.get('search:complete');
        batchFn?.({
          searchId: req.searchId,
          results: [
            {
              slots: [
                { word: 'stray', dictName: 'Core English', dictIndex: 0, wordId: 1, logFreq: 50000, canonLen: 5, hasDefinition: false },
                { word: 'pastry', dictName: 'Core English', dictIndex: 0, wordId: 2, logFreq: 52000, canonLen: 6, hasDefinition: true }
              ],
              jointScore: 102000
            }
          ],
          progress: { wordsScanned: 500, totalFound: 1 }
        });
        completeFn?.({
          searchId: req.searchId,
          totalMatches: 1,
          wordsScanned: 500,
          elapsedMs: 1.8,
          planExplain: 'JoinPlan[S2:PrefixAnagProbe -> S1:ExactProbe]',
          isMultiSlot: true,
          activeDicts: []
        });
        return req.searchId ?? 1;
      }),
      cancelSearch: vi.fn().mockResolvedValue(true),
      getDefinitions: vi.fn().mockResolvedValue({
        word: 'pastry',
        definitions: [{ dictName: 'Core English', headword: 'pastry', qualifier: 'n.', html: '<b>baked</b> dough', plainText: 'baked dough' }],
        webLinks: [{ providerId: 'onelook', providerName: 'OneLook', url: 'https://www.onelook.com/?w=pastry' }]
      }),
      openWebLookup: vi.fn().mockResolvedValue('https://www.onelook.com/?w=pastry'),
      openExternalURL: vi.fn().mockResolvedValue(undefined),
      getConfig: vi.fn().mockResolvedValue({
        configVersion: '0.1.0',
        theme: 'dark',
        uiZoom: 100,
        fonts: { uiFont: '', patternFont: '', resultFont: '', defFont: '', baseSize: 14 },
        atMacro: '[aeiou]',
        hashMacro: '[^aeiou]',
        defaultWebProvider: 'onelook',
        webProviders: [],
        dictSearchPaths: [],
        dictionaries: []
      }),
      updateConfig: vi.fn(),
      resetConfig: vi.fn(),
      onEvent: vi.fn().mockImplementation(<K extends keyof WailsEventMap>(ev: K, cb: (d: WailsEventMap[K]) => void) => {
        handlers.set(ev, cb as (data: unknown) => void);
        return () => handlers.delete(ev);
      })
    };
    setBackendForTesting(mock);
  });

  it('runs a multi-slot query and renders dictionary sidebar and tuple results', async () => {
    const { getByLabelText, getByText } = render(App);

    await waitFor(() => {
      expect(getByText('Core English')).toBeInTheDocument();
    });

    const input = getByLabelText('Query pattern') as HTMLInputElement;
    await fireEvent.input(input, { target: { value: 'X, p<X> & !pX' } });
    await fireEvent.keyDown(input, { key: 'Enter' });

    await waitFor(() => {
      expect(mock.startSearch).toHaveBeenCalled();
      expect(getByText(/1 matches/)).toBeInTheDocument();
    });
  });

  it('opens accessible syntax modal with F1 and loads example into query bar', async () => {
    const { getByRole, getAllByText, getByLabelText, queryByRole } = render(App);

    await fireEvent.keyDown(window, { key: 'F1' });
    const dialog = getByRole('dialog');
    expect(dialog).toHaveAttribute('aria-modal', 'true');

    const tryButtons = getAllByText('Try');
    await fireEvent.click(tryButtons[0]);

    expect(queryByRole('dialog')).not.toBeInTheDocument();
    const input = getByLabelText('Query pattern') as HTMLInputElement;
    expect(input.value).toBe('X, upX');
  });

  it('displays the Wordlawn logo in the header and opens the About dialog with the icon', async () => {
    const { getByTestId, getByRole, queryByRole } = render(App);

    const logo = getByTestId('app-logo');
    expect(logo.getAttribute('src')).toBe('/icon.png');

    await fireEvent.click(getByTestId('app-brand-btn'));
    const dialog = getByRole('dialog');
    expect(dialog).toHaveAttribute('aria-modal', 'true');
    expect(getByTestId('about-icon').getAttribute('src')).toBe('/icon.png');

    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(queryByRole('dialog')).not.toBeInTheDocument();
  });
});
