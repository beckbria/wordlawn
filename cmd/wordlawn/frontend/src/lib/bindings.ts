import { Call, Events } from '@wailsio/runtime';
import type {
  BuildDictionaryRequest,
  BuildDictionaryResult,
  Config,
  ConfigPatch,
  DictionaryInfo,
  LayoutMode,
  LookupResult,
  SearchBatchEvent,
  SearchCancelledEvent,
  SearchCompleteEvent,
  SearchErrorEvent,
  SearchMode,
  SearchRequest,
  ThemeMode,
  ValidateRequest,
  ValidationResult,
  WordListPage,
  WordListRequest,
  ZoomAction
} from './types';

export type UnsubscribeFn = () => void;

export interface WailsEventMap {
  'search:batch': SearchBatchEvent;
  'search:complete': SearchCompleteEvent;
  'search:error': SearchErrorEvent;
  'search:cancelled': SearchCancelledEvent;
  'dicts:updated': DictionaryInfo[];
  'build:progress': string;
  'ui:open-settings': null;
  'ui:open-font-settings': null;
  'ui:open-about': null;
  'ui:open-dict-builder': null;
  'ui:set-mode': SearchMode;
  'ui:set-layout': LayoutMode;
  'ui:toggle-cheatsheet': null;
  'ui:toggle-sidebar': null;
  'ui:toggle-definitions': null;
  'ui:toggle-plan': null;
  'ui:focus-query': null;
  'ui:set-theme': ThemeMode;
  'ui:zoom': ZoomAction;
}

export interface WordlawnBackend {
  listDictionaries(): Promise<DictionaryInfo[]>;
  setEnabled(id: string, enabled: boolean): Promise<DictionaryInfo[]>;
  setAlias(id: string, alias: string): Promise<DictionaryInfo[]>;
  reorderDictionaries(orderedIds: string[]): Promise<DictionaryInfo[]>;
  browseAndAddDictionaries(): Promise<DictionaryInfo[]>;
  browseAndAddDirectory(): Promise<DictionaryInfo[]>;
  removeDictionary(id: string): Promise<DictionaryInfo[]>;
  openDictionaryDirectory(id: string): Promise<void>;
  getDictionaryWords(req: WordListRequest): Promise<WordListPage>;

  browseInputDictionarySource(): Promise<string>;
  browseFrequencyFile(): Promise<string>;
  browseSaveWLDFile(defaultPath: string): Promise<string>;
  buildDictionary(req: BuildDictionaryRequest): Promise<BuildDictionaryResult>;

  validateQuery(req: ValidateRequest): Promise<ValidationResult>;
  startSearch(req: SearchRequest): Promise<number>;
  cancelSearch(searchId: number): Promise<boolean>;

  getDefinitions(word: string): Promise<LookupResult>;
  openWebLookup(word: string, providerId: string): Promise<string>;
  openExternalURL(rawUrl: string): Promise<void>;

  getConfig(): Promise<Config>;
  updateConfig(patch: ConfigPatch): Promise<Config>;
  resetConfig(resetDictionaries: boolean): Promise<Config>;

  onEvent<K extends keyof WailsEventMap>(
    eventName: K,
    handler: (data: WailsEventMap[K]) => void
  ): UnsubscribeFn;
}

const FQN = {
  listDictionaries: 'wordlawn/cmd/wordlawn/app.DictionaryService.ListDictionaries',
  setEnabled: 'wordlawn/cmd/wordlawn/app.DictionaryService.SetEnabled',
  setAlias: 'wordlawn/cmd/wordlawn/app.DictionaryService.SetAlias',
  reorderDictionaries: 'wordlawn/cmd/wordlawn/app.DictionaryService.ReorderDictionaries',
  browseAndAddDictionaries: 'wordlawn/cmd/wordlawn/app.DictionaryService.BrowseAndAddDictionaries',
  browseAndAddDirectory: 'wordlawn/cmd/wordlawn/app.DictionaryService.BrowseAndAddDirectory',
  removeDictionary: 'wordlawn/cmd/wordlawn/app.DictionaryService.RemoveDictionary',
  openDictionaryDirectory: 'wordlawn/cmd/wordlawn/app.DictionaryService.OpenDictionaryDirectory',
  getDictionaryWords: 'wordlawn/cmd/wordlawn/app.DictionaryService.GetDictionaryWords',

  browseInputDictionarySource: 'wordlawn/cmd/wordlawn/app.ToolsService.BrowseInputDictionarySource',
  browseFrequencyFile: 'wordlawn/cmd/wordlawn/app.ToolsService.BrowseFrequencyFile',
  browseSaveWLDFile: 'wordlawn/cmd/wordlawn/app.ToolsService.BrowseSaveWLDFile',
  buildDictionary: 'wordlawn/cmd/wordlawn/app.ToolsService.BuildDictionary',

  validateQuery: 'wordlawn/cmd/wordlawn/app.SearchService.ValidateQuery',
  startSearch: 'wordlawn/cmd/wordlawn/app.SearchService.StartSearch',
  cancelSearch: 'wordlawn/cmd/wordlawn/app.SearchService.CancelSearch',

  getDefinitions: 'wordlawn/cmd/wordlawn/app.LookupService.GetDefinitions',
  openWebLookup: 'wordlawn/cmd/wordlawn/app.LookupService.OpenWebLookup',
  openExternalURL: 'wordlawn/cmd/wordlawn/app.LookupService.OpenExternalURL',

  getConfig: 'wordlawn/cmd/wordlawn/app.ProfileService.GetConfig',
  updateConfig: 'wordlawn/cmd/wordlawn/app.ProfileService.UpdateConfig',
  resetConfig: 'wordlawn/cmd/wordlawn/app.ProfileService.ResetConfig'
} as const;

const wailsBackend: WordlawnBackend = {
  listDictionaries: () => Call.ByName(FQN.listDictionaries),
  setEnabled: (id, enabled) => Call.ByName(FQN.setEnabled, id, enabled),
  setAlias: (id, alias) => Call.ByName(FQN.setAlias, id, alias),
  reorderDictionaries: (orderedIds) => Call.ByName(FQN.reorderDictionaries, orderedIds),
  browseAndAddDictionaries: () => Call.ByName(FQN.browseAndAddDictionaries),
  browseAndAddDirectory: () => Call.ByName(FQN.browseAndAddDirectory),
  removeDictionary: (id) => Call.ByName(FQN.removeDictionary, id),
  openDictionaryDirectory: (id) => Call.ByName(FQN.openDictionaryDirectory, id),
  getDictionaryWords: (req) => Call.ByName(FQN.getDictionaryWords, req),

  browseInputDictionarySource: () => Call.ByName(FQN.browseInputDictionarySource),
  browseFrequencyFile: () => Call.ByName(FQN.browseFrequencyFile),
  browseSaveWLDFile: (defaultPath) => Call.ByName(FQN.browseSaveWLDFile, defaultPath),
  buildDictionary: (req) => Call.ByName(FQN.buildDictionary, req),

  validateQuery: (req) => Call.ByName(FQN.validateQuery, req),
  startSearch: (req) => Call.ByName(FQN.startSearch, req),
  cancelSearch: (searchId) => Call.ByName(FQN.cancelSearch, searchId),

  getDefinitions: (word) => Call.ByName(FQN.getDefinitions, word),
  openWebLookup: (word, providerId) => Call.ByName(FQN.openWebLookup, word, providerId),
  openExternalURL: (rawUrl) => Call.ByName(FQN.openExternalURL, rawUrl),

  getConfig: () => Call.ByName(FQN.getConfig),
  updateConfig: (patch) => Call.ByName(FQN.updateConfig, patch),
  resetConfig: (resetDictionaries) => Call.ByName(FQN.resetConfig, resetDictionaries),

  onEvent: <K extends keyof WailsEventMap>(
    eventName: K,
    handler: (data: WailsEventMap[K]) => void
  ): UnsubscribeFn => {
    return Events.On(eventName, (ev: { data: WailsEventMap[K] }) => {
      handler(ev.data);
    });
  }
};

let activeBackend: WordlawnBackend = wailsBackend;

export function getBackend(): WordlawnBackend {
  return activeBackend;
}

export function setBackendForTesting(mock: WordlawnBackend | null): void {
  activeBackend = mock ?? wailsBackend;
}

// Returns true inside the native Wails v3 desktop WebView (which owns OS menu accelerators),
// returning false in headless "-tags server" browser mode and Vitest.
export function isDesktopWebview(): boolean {
  if (typeof window === 'undefined') return false;
  const w = window as unknown as {
    _wails?: {
      flags?: { server?: boolean };
      environment?: { OS?: string; PlatformInfo?: { mode?: string } };
    };
  };
  if (w._wails?.flags?.server === true || w._wails?.environment?.PlatformInfo?.mode === 'server') {
    return false;
  }
  const os = w._wails?.environment?.OS;
  return os === 'windows' || os === 'linux' || os === 'darwin';
}
