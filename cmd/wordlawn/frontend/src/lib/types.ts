export type ThemeMode = 'dark' | 'light' | 'system';
export type LayoutMode = 'tiled' | 'unified';
export type SearchMode = 'word' | 'phrase';
export type ZoomAction = 'in' | 'out' | 'reset';
export type SortMode = 'freq' | 'smart' | 'alpha' | 'alpha-desc' | 'len' | 'len-desc' | 'dict';

export interface DictionaryInfo {
  id: string;
  path: string;
  name: string;
  alias: string;
  description: string;
  fileSize: number;
  wordCount: number;
  maxWordLength: number;
  hasFrequencies: boolean;
  hasDefinitions: boolean;
  enabled: boolean;
}

export interface WordListRequest {
  dictId: string;
  prefix: string;
  offset: number;
  limit: number;
}

export interface WordListPage {
  dictName: string;
  total: number;
  offset: number;
  words: string[];
}

export interface BuildDictionaryRequest {
  inputPath: string;
  outputPath: string;
  freqPath: string;
  description: string;
  minLen: number;
  maxLen: number;
  tsv: boolean;
  addToList: boolean;
}

export interface BuildDictionaryResult {
  outputPath: string;
  wordCount: number;
  fileSize: number;
  hasFrequencies: boolean;
  hasDefinitions: boolean;
}

export interface ValidateRequest {
  query: string;
  phraseMode: boolean;
  minLength: number;
  maxLength: number;
  atMacro: string;
  hashMacro: string;
}

export interface VarSummary {
  name: string;
  minLen: number;
  maxLen: number;
}

export interface ValidationResult {
  valid: boolean;
  message: string;
  hint?: string;
  errorStart: number;
  errorEnd: number;
  slotCount: number;
  isMultiSlot: boolean;
  planExplain?: string;
  vars?: VarSummary[];
}

export interface SearchRequest {
  searchId?: number;
  query: string;
  phraseMode: boolean;
  minLength: number;
  maxLength: number;
  atMacro: string;
  hashMacro: string;
  exclusiveDigitVars: boolean;
  showBalances: boolean;
  entryCategories: string[];
  sortMode: SortMode;
  limit: number;
}

export interface MatchedWord {
  word: string;
  annotation?: string;
  dictName: string;
  dictIndex: number;
  wordId: number;
  logFreq: number;
  canonLen: number;
  hasDefinition: boolean;
}

export interface VarBinding {
  name: string;
  value: string;
}

export interface ResultTuple {
  slots: MatchedWord[];
  bindings?: VarBinding[];
  balance?: string;
  balanceLetters?: number;
  jointScore: number;
}

export interface SearchProgress {
  wordsScanned: number;
  totalFound: number;
}

export interface SearchBatchEvent {
  searchId: number;
  results: ResultTuple[];
  progress: SearchProgress;
}

export interface SearchCompleteEvent {
  searchId: number;
  totalMatches: number;
  wordsScanned: number;
  elapsedMs: number;
  planExplain: string;
  isMultiSlot: boolean;
  activeDicts: DictionaryInfo[];
}

export interface SearchErrorEvent {
  searchId: number;
  message: string;
}

export interface SearchCancelledEvent {
  searchId: number;
}

export interface DefinitionCard {
  dictName: string;
  headword: string;
  qualifier?: string;
  html: string;
  plainText: string;
}

export interface WebLink {
  providerId: string;
  providerName: string;
  url: string;
}

export interface LookupResult {
  word: string;
  definitions: DefinitionCard[];
  webLinks: WebLink[];
}

export interface WebProvider {
  id: string;
  name: string;
  urlTemplate: string;
}

export interface FontConfig {
  uiFont: string;
  patternFont: string;
  resultFont: string;
  defFont: string;
  baseSize: number;
}

export interface DictConfig {
  path: string;
  name: string;
  alias: string;
  enabled: boolean;
}

export interface Config {
  configVersion: string;
  theme: ThemeMode;
  uiZoom: number;
  fonts: FontConfig;
  atMacro: string;
  hashMacro: string;
  defaultWebProvider: string;
  webProviders: WebProvider[];
  dictSearchPaths: string[];
  dictionaries: DictConfig[];
}

export interface ConfigPatch {
  theme?: ThemeMode;
  uiZoom?: number;
  fonts?: FontConfig;
  atMacro?: string;
  hashMacro?: string;
  defaultWebProvider?: string;
  webProviders?: WebProvider[];
}
