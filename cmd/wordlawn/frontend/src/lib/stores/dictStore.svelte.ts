import { getBackend } from '../bindings';
import type { DictionaryInfo } from '../types';

export function createDictStore() {
  let dictionaries = $state<DictionaryInfo[]>([]);
  let error = $state<string>('');

  return {
    get dictionaries() {
      return dictionaries;
    },
    get enabledDictionaries() {
      return dictionaries.filter((d) => d.enabled);
    },
    get error() {
      return error;
    },
    setFromEvent(next: DictionaryInfo[]) {
      dictionaries = next;
    },
    async load() {
      try {
        dictionaries = await getBackend().listDictionaries();
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async setEnabled(id: string, enabled: boolean) {
      try {
        dictionaries = await getBackend().setEnabled(id, enabled);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async setAlias(id: string, alias: string) {
      try {
        dictionaries = await getBackend().setAlias(id, alias);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async reorder(orderedIds: string[]) {
      try {
        dictionaries = await getBackend().reorderDictionaries(orderedIds);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async browseAddFiles() {
      try {
        dictionaries = await getBackend().browseAndAddDictionaries();
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async browseAddDirectory() {
      try {
        dictionaries = await getBackend().browseAndAddDirectory();
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async remove(id: string) {
      try {
        dictionaries = await getBackend().removeDictionary(id);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    },
    async openDirectory(id: string) {
      try {
        await getBackend().openDictionaryDirectory(id);
        error = '';
      } catch (e) {
        error = e instanceof Error ? e.message : String(e);
      }
    }
  };
}
