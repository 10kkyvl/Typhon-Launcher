import { afterEach, describe, expect, it } from 'vitest';
import { locale, msg, type MessageKey } from '../i18n';
import { errEmulators } from '../i18n/catalog/ru/errEmulators';
import { errLibrary } from '../i18n/catalog/ru/errLibrary';
import { actionErrorText, isClauseCode, lateErrorText, restates } from './errors';

// Every caller that composes an action and a reason, and the actions it passes, read from its source, so
// a new action or a new caller is met by the tables below without being listed by hand.
const sources = import.meta.glob<string>(['../../**/*.svelte', '../../**/*.ts', '!../../**/*.test.ts', '!../../**/node_modules/**'], {
  query: '?raw',
  import: 'default',
  eager: true,
});
// `composed` is a common word (a text field has composed input too): its callers are known by importing it
// from this module, by name or as a namespace, whatever the quotes or the way the path is written.
const NAMED = /\b(?:actionErrorText|lateErrorText|propertiesErrorText)\b/;
const IMPORT = /import\s*(?:\{([^}]*)\}|\*\s*as\s+\w+)\s*from\s*['"]([^'"]+)['"]/g;
function composes(path: string, source: string): boolean {
  if (NAMED.test(source)) return true;
  return [...source.matchAll(IMPORT)].some(([, names, from]) => {
    const here = /(?:^|\/)library\/errors$/.test(from) || (path.startsWith('./') && from === './errors');
    return here && (names === undefined || /\bcomposed\b/.test(names));
  });
}
const DEFINED = ['./errors.ts', '../game/propertiesErrors.ts'];
const callers = Object.entries(sources).filter(([path, source]) => composes(path, source) && !DEFINED.includes(path));
// `errorText` is the properties dialog's name for propertiesErrorText, `refusal` the collection editor's
// way to actionErrorText; `composed` takes the action first.
const keysPassedTo = (call: RegExp) =>
  [...new Set(callers.flatMap(([, source]) => [...source.matchAll(call)].flatMap((found) => [...found[1].matchAll(/'([\w.]+)'/g)].map((key) => key[1]))))].sort();
const actions = [
  ...new Set([
    ...keysPassedTo(/\b(?:actionErrorText|errorText|refusal)\(\s*[\w.$]+\s*,\s*(?:msg|\$t)\(([^)]*)\)/g),
    ...keysPassedTo(/\bcomposed\(\s*(?:msg|\$t)\(([^)]*)\)/g),
  ]),
].sort();
const lateActions = keysPassedTo(/\blateErrorText\(\s*[\w.$]+\s*,\s*(?:msg|\$t)\(([^)]*)\)/g);

const words: Record<string, string> = { ...errLibrary, ...errEmulators };
const clauses = Object.keys(words).filter(isClauseCode);
const withWords = Object.keys(words).filter((code) => /^(library|emulators)\./.test(code));
const failure = (code: string) => new Error(`typhon:${code}: detail`);
const normal = (text: string) => text.trim().replace(/\.$/, '').toLocaleLowerCase();
const colons = (text: string) => (text.match(/:/g) ?? []).length;
// The proper names the error and action words hold, read from their catalogs: such a name may follow a
// colon with its capital.
const PROPER = ['BIOS', 'CrossOver', 'Discord', 'IGDB', 'PCSX2', 'PS3', 'PS4', 'RPCS3', 'Steam', 'Typhon', 'Vita3K', 'Windows'];
const capitalAfterColon = (text: string) =>
  [...text.matchAll(/:\s+(\S+)/g)].some(([, word]) => /^\p{Lu}/u.test(word) && !PROPER.includes(word.replace(/[^\p{L}\p{N}]+$/u, '')));

afterEach(() => locale.set('ru'));

describe('actionErrorText over every clause code and every action its callers pass', () => {
  it('knows a caller of composed by its import, however it is written, and not by the word', () => {
    expect(composes('../components/X.svelte', "import { composed } from '../library/errors';")).toBe(true);
    expect(composes('../components/X.svelte', 'import { composed as say } from "../library/errors";')).toBe(true);
    expect(composes('../components/X.svelte', "import * as errors from '../library/errors';")).toBe(true);
    expect(composes('./sibling.ts', "import { composed } from './errors';")).toBe(true);
    expect(composes('../components/X.svelte', "import { composed } from './errors';")).toBe(false);
    expect(composes('../components/X.svelte', 'function composed(key: string) {}\ncomposed(1);')).toBe(false);
    expect(composes('../components/X.svelte', "import { libraryErrorText } from '../library/errors';")).toBe(false);
  });

  it('reads the callers: the emulator prompts, the image dialog, the properties dialog and its compatibility switch, the status dialog, the emulators card, the game page, the library, the catalog, the installed screen, the downloads, the game menu, the library dialogs, the stores and the overlay', () => {
    expect(callers.map(([path]) => path).sort()).toEqual([
      '../components/AddImageModal.svelte',
      '../components/BiosNeededModal.svelte',
      '../components/CollectionModal.svelte',
      '../components/EmulatorBusyModal.svelte',
      '../components/EmulatorNeededModal.svelte',
      '../components/GameQuickMenu.svelte',
      '../components/GamePropertiesModal.svelte',
      '../components/GameStatusModal.svelte',
      '../components/GameTagsModal.svelte',
      '../components/RandomGameModal.svelte',
      '../components/installDialog.svelte.ts',
      '../game/compatSwitch.svelte.ts',
      '../stores/collections.ts',
      '../stores/completionHints.ts',
      '../stores/pendingLaunch.ts',
      '../stores/watchlist.ts',
      '../../routes/catalog/CatalogResults.svelte',
      '../../routes/catalog/catalogPageData.svelte.ts',
      '../../routes/downloads/CompletedRow.svelte',
      '../../routes/game/GameActions.svelte',
      '../../routes/game/gamePageData.svelte.ts',
      '../../routes/installed/InstalledAddGame.svelte',
      '../../routes/installed/InstalledList.svelte',
      '../../routes/installed/installedGame.ts',
      '../../overlay/OverlayGame.svelte',
      '../../routes/library/Library.svelte',
      '../../routes/settings/EmulatorsCard.svelte',
    ].sort());
    expect(actions).toEqual(
      expect.arrayContaining([
        'emul.saveFailed',
        'emul.busyCloseFailed',
        'emul.saveFailedFor',
        'emul.biosOpenFailed',
        'emul.addFailed',
        'games.collectionsLoadFailed',
        'games.errorFavoriteFailed',
        'games.errorPlayFailed',
        'games.steamFailed',
        'modals.collectionDeleteFailed',
        'modals.collectionSaveFailed',
        'modals.gameStatusUpdateFailed',
        'modals.gameTagsSaveFailed',
        'modals.tagSuggestionsFailed',
        'overlay.closeGameFailed',
        'modals.compatEnableFailed',
        'modals.compatDisableFailed',
        'modals.propertiesExeSaveFailed',
        'games.blocks.statusDateFailedReason',
      ]),
    );
    expect(clauses).toEqual(expect.arrayContaining(['emulators.save_failed', 'emulators.windows_program', 'library.no_executable']));
  });

  // A late answer arrives after its surface is gone: each of the four emulator dialogs, the status
  // dialog and the game page says it naming its target.
  it('reads the late toasts, each with an action that names its target', () => {
    expect(lateActions).toEqual(
      [
        'emul.addFailedFor',
        'emul.biosOpenFailedFor',
        'emul.busyCloseFailed',
        'emul.coverFailedFor',
        'emul.openSiteFailedFor',
        'emul.imageSaveFailedFor',
        'emul.saveFailedFor',
        'errLibrary.watchlistErrFallback',
        'games.addToLibraryFailedFor',
        'games.errorPlayFailedFor',
        'games.errorStopFailedFor',
        'games.hideFailedFor',
        'games.installedAddFailedFor',
        'games.installedChooseExeFailedFor',
        'games.shortcutCreateFailedFor',
        'games.shortcutRemoveFailedFor',
        'games.steamAddFailedFor',
        'games.steamRemoveFailedFor',
        'library.menuFolderFailedFor',
        'library.menuSavesFailedFor',
        'modals.gameStatusDateFailedFor',
        'modals.gameStatusFailedFor',
      ].sort(),
    );
  });

  // A reason Go gives for the failure of the very action said before it says the cause, not the action
  // again ("Could not look for a cover for X. Could not look for a cover: …").
  for (const lang of ['ru', 'en'] as const) {
    it(`${lang}: the reasons of a failed cover search and a failed emulator path repeat no four words of any action`, () => {
      locale.set(lang);
      const runs = (text: string) => {
        const said = text.toLocaleLowerCase().split(/[^\p{L}\p{N}]+/u).filter(Boolean);
        return said.slice(0, -3).map((_, at) => said.slice(at, at + 4).join(' '));
      };
      const wrong: string[] = [];
      for (const [compose, keys] of [[actionErrorText, actions], [lateErrorText, lateActions]] as const) {
        for (const key of keys) {
          const action = msg(key as MessageKey, { emulator: 'RPCS3', title: 'Okami' });
          for (const code of ['emulators.cover_lookup_failed', 'emulators.save_failed']) {
            const reason = msg(code as MessageKey);
            const again = runs(action).filter((run) => runs(reason).includes(run));
            if (again.length) wrong.push(`${key} × ${code}: ${compose(failure(code), action)}`);
          }
        }
      }
      expect(wrong).toEqual([]);
    });
  }

  for (const lang of ['ru', 'en'] as const) {
    it(`${lang}: says each thing once, keeps the reason, never stacks two colons and puts no capital after one`, () => {
      locale.set(lang);
      const wrong: string[] = [];
      for (const key of actions) {
        const action = msg(key as MessageKey, { emulator: 'RPCS3', title: 'Okami' });
        for (const code of clauses) {
          const reason = msg(code as MessageKey);
          const text = actionErrorText(failure(code), action);
          const parts = text.split(/[.:]\s+/).map(normal);
          const said = (part: string) => parts.filter((other) => other === normal(part)).length;
          if (new Set(parts).size !== parts.length) wrong.push(`repeats: ${text}`);
          if (colons(text) > 1) wrong.push(`colons: ${text}`);
          if (capitalAfterColon(text)) wrong.push(`capital after a colon: ${text}`);
          if (text.includes('..')) wrong.push(`periods: ${text}`);
          if (said(action) !== 1) wrong.push(`action not said once: ${text}`);
          if (restates(code, action) ? text !== action : !normal(text).includes(normal(reason))) wrong.push(`reason lost: ${text}`);
        }
      }
      expect(wrong).toEqual([]);
    });
  }

  for (const lang of ['ru', 'en'] as const) {
    it(`${lang}: a late failure opens with its action and says every reason, a sentence's too, after it`, () => {
      locale.set(lang);
      const wrong: string[] = [];
      for (const key of lateActions) {
        const action = msg(key as MessageKey, { emulator: 'RPCS3', title: 'Okami' });
        for (const code of withWords) {
          const reason = msg(code as MessageKey);
          const text = lateErrorText(failure(code), action);
          const parts = text.split(/[.:]\s+/).map(normal);
          if (!text.startsWith(action.replace(/\.$/, ''))) wrong.push(`action not first: ${text}`);
          if (parts.filter((part) => part === normal(action)).length !== 1) wrong.push(`action not said once: ${text}`);
          if (new Set(parts).size !== parts.length) wrong.push(`repeats: ${text}`);
          if (colons(text) > 1) wrong.push(`colons: ${text}`);
          if (capitalAfterColon(text)) wrong.push(`capital after a colon: ${text}`);
          if (text.includes('..')) wrong.push(`periods: ${text}`);
          if (restates(code, action) ? text !== action : !normal(text).includes(normal(reason))) wrong.push(`reason lost: ${text}`);
        }
      }
      expect(wrong).toEqual([]);
    });
  }

  it.each([
    ['ru', 'emulators.save_failed', 'emul.saveFailed', 'Не удалось сохранить путь к эмулятору: настройки лаунчера не записались'],
    ['en', 'emulators.save_failed', 'emul.saveFailed', 'Could not save the emulator path. The launcher settings could not be written'],
    ['ru', 'emulators.cover_lookup_failed', 'emul.coverFailed', 'Не удалось найти обложку: поиск обложек недоступен'],
    ['en', 'emulators.cover_lookup_failed', 'emul.coverFailed', 'Could not look for a cover. The cover search is unavailable'],
    [
      'ru',
      'emulators.windows_program',
      'emul.saveFailed',
      'Не удалось сохранить путь к эмулятору. На этой системе программа для Windows не подходит: нужна версия эмулятора для неё',
    ],
    [
      'en',
      'emulators.windows_program',
      'emul.saveFailed',
      'Could not save the emulator path. A Windows program does not work on this system: use the emulator build made for it',
    ],
    ['ru', 'emulators.not_exe', 'emul.saveFailed', 'Не удалось сохранить путь к эмулятору: нужен исполняемый файл эмулятора (.exe)'],
    ['en', 'emulators.not_exe', 'emul.saveFailed', 'Could not save the emulator path. An emulator executable (.exe) is required'],
    ['en', 'library.no_executable', 'modals.propertiesExeSaveFailed', 'Could not save the executable. Executable file not found'],
    ['ru', 'library.crossover_unavailable', 'modals.propertiesExeSaveFailed', 'Не удалось сохранить исполняемый файл. CrossOver не установлен или недоступен'],
    ['en', 'library.moving', 'emul.saveFailed', 'Could not save the emulator path. The game is being moved. Wait until the move finishes'],
    [
      'ru',
      'library.state_unreadable',
      'emul.saveFailed',
      'Не удалось сохранить путь к эмулятору: файлы библиотеки не удалось прочитать, изменение не сохранено; перезапустите лаунчер',
    ],
  ] as const)('%s %s after %s reads "%s"', (lang, code, action, expected) => {
    locale.set(lang);
    expect(actionErrorText(failure(code), msg(action))).toBe(expected);
  });
});
