import { afterEach, describe, expect, it } from 'vitest';
import { hasMessage, locale, msg, type MessageKey } from '../i18n';
import { errEmulators } from '../i18n/catalog/ru/errEmulators';
import { errLibrary } from '../i18n/catalog/ru/errLibrary';
import { goSources } from '../testing/sources';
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
const NAMED = /\b(?:actionErrorText|lateErrorText|lateGameErrorText|lateMarkError|markError|propertiesErrorText|screenshotErrorText|saveBackupErrorText|networkActionErrorText)\b/;
const IMPORT = /import\s*(?:\{([^}]*)\}|\*\s*as\s+\w+)\s*from\s*['"]([^'"]+)['"]/g;
function composes(path: string, source: string): boolean {
  if (NAMED.test(source)) return true;
  return [...source.matchAll(IMPORT)].some(([, names, from]) => {
    const here = /(?:^|\/)library\/errors$/.test(from) || (path.startsWith('./') && from === './errors');
    return here && (names === undefined || /\bcomposed\b/.test(names));
  });
}
// The modules that define or pass on the helpers (services/library re-exports markError).
const DEFINED = ['./errors.ts', '../game/propertiesErrors.ts', '../game/markMessages.ts', '../services/library.ts', '../network/networkText.ts', '../savebackup/messages.ts'];
const callers = Object.entries(sources).filter(([path, source]) => composes(path, source) && !DEFINED.includes(path));
// `errorText` is the properties dialog's name for propertiesErrorText, `refusal` the collection editor's
// way to actionErrorText, screenshotErrorText the screenshots block's, markError and lateMarkError the
// favourite's; `composed` takes the action first.
// `bp` is Big Picture's typed way to its catalog; lateGameErrorText takes the keys themselves, the one that
// names the game and the plain one.
const keysIn = (source: string, call: RegExp) => [...source.matchAll(call)].flatMap((found) => [...found[1].matchAll(/'([\w.]+)'/g)].map((key) => key[1]));
const ACTION_CALLS = [/\b(?:actionErrorText|errorText|refusal|markError|screenshotErrorText|saveBackupErrorText|networkActionErrorText)\(\s*[\w.$]+\s*,\s*(?:msg|\$t|bp)\(([^)]*)\)/g, /\bcomposed\(\s*(?:msg|\$t|bp)\(([^)]*)\)/g];
const LATE_CALLS = [/\b(?:lateErrorText|lateMarkError)\(\s*[\w.$]+\s*,\s*(?:msg|\$t|bp)\(([^)]*)\)/g, /\blateGameErrorText\(\s*[\w.$]+\s*,[^,]+,(\s*'[\w.]+'\s*,\s*'[\w.]+'\s*)\)/g];
const keysPassedTo = (calls: RegExp[]) => [...new Set(callers.flatMap(([, source]) => calls.flatMap((call) => keysIn(source, call))))].sort();
const actions = keysPassedTo(ACTION_CALLS);
const lateActions = keysPassedTo(LATE_CALLS);

// The codes Go declares for the settings, the screenshots, the overlay and the achievements, with their words.
const OTHER_DOMAINS = /(?:uierr\.(?:New|Wrap)\(\s*|=\s*)"((?:settings|screenshots|overlay|achievements)\.[a-z0-9_]+)"/g;
const otherCodes = [...new Set(Object.values(goSources).flatMap((text) => [...text.matchAll(OTHER_DOMAINS)].map((found) => found[1])))];
const words: Record<string, string> = {
  ...errLibrary,
  ...errEmulators,
  ...Object.fromEntries(otherCodes.filter((code) => hasMessage(code)).map((code) => [code, msg(code as MessageKey)])),
};
const clauses = Object.keys(words).filter(isClauseCode);
const failure = (code: string) => new Error(`typhon:${code}: detail`);
const normal = (text: string) => text.trim().replace(/\.$/, '').toLocaleLowerCase();
const colons = (text: string) => (text.match(/:/g) ?? []).length;
// The proper names the error and action words hold, read from their catalogs: such a name may follow a
// colon with its capital.
const PROPER = ['BIOS', 'CrossOver', 'Discord', 'IGDB', 'PCSX2', 'PS3', 'PS4', 'RPCS3', 'Steam', 'Typhon', 'Vita3K', 'Windows'];
const capitalAfterColon = (text: string) =>
  [...text.matchAll(/:\s+(\S+)/g)].some(([, word]) => /^\p{Lu}/u.test(word) && !PROPER.includes(word.replace(/[^\p{L}\p{N}]+$/u, '')));

// The codes a caller's method can answer: the watch list's store calls the watch list, the settings callers
// the settings (the general tab the overlay too), the achievements card, the statistics lists and the
// screenshots store their own service, the external-library import its own and the library's that adds the games, every other caller
// the library or the emulators.
const ANSWERS: Record<string, RegExp> = {
  '../stores/watchlist.ts': /^watchlist\./,
  './extlibSummary.ts': /^(extlib|library)\./,
  '../components/LibrarySetupModal.svelte': /^settings\./,
  '../bigpicture/components/LibrarySetup.svelte': /^settings\./,
  '../components/SourcesNoticeModal.svelte': /^settings\./,
  '../../routes/settings/LibraryFoldersRow.svelte': /^settings\./,
  '../../routes/settings/GeneralTab.svelte': /^(settings|overlay)\./,
  '../components/GameSaves.svelte': /^library\./,
  '../components/AchievementsCard.svelte': /^achievements\./,
  '../../routes/stats/StatsUnlocks.svelte': /^achievements\./,
  '../../routes/stats/StatsSessions.svelte': /^playlog\./,
  '../stores/screenshots.ts': /^screenshots\./,
  '../../routes/game/GameScreenshots.svelte': /^screenshots\./,
  '../stores/network.ts': /^settings\./,
  '../../routes/settings/NetworkSettingsCard.svelte': /^settings\./,
};
const answers = (path: string) => Object.keys(words).filter((code) => (ANSWERS[path] ?? /^(library|emulators)\./).test(code));
const NAMES = { emulator: 'RPCS3', title: 'Okami' };

// Whether a reason says its action again: past the opening both share ("Не удалось", "Could not"), the
// reason's words all stand in the action, or the reason is itself a failed action ("could not save the
// watch list") naming two of the action's words. Articles, prepositions, the word "game" and the names
// put in do not count.
const OPENING = /^\s*(?:не удалось|could not|failed to)\s+/iu;
const SMALL = new Set(['a', 'an', 'and', 'for', 'from', 'in', 'is', 'of', 'the', 'this', 'to', 'в', 'во', 'для', 'и', 'из', 'к', 'на', 'о', 'об', 'по', 'с', 'со', 'game', 'игра', 'игры', 'игру', 'okami', 'rpcs3']);
const contentOf = (text: string) => new Set(text.replace(OPENING, '').toLocaleLowerCase().split(/[^\p{L}\p{N}]+/u).filter((word) => word && !SMALL.has(word)));
function sayTwice(action: string, reason: string): boolean {
  const own = contentOf(action);
  const said = [...contentOf(reason)];
  const shared = said.filter((word) => own.has(word));
  return shared.length > 0 && (shared.length === said.length || (OPENING.test(reason) && shared.length >= 2));
}
// Pairs whose words meet while the reason says something the action does not, or whose method never
// answers the code, each with the reason.
const APART: Record<string, string> = {
  'emul.biosOpenFailedFor emulators.bios_dir_unknown': 'says why the folder did not open: the emulator does not say where it keeps its BIOS',
  'emul.openDialogFailed library.executable_picker_failed': "SelectEmulator never answers it: only SelectGameExecutable runs CrossOver's picker",
  'games.installedOpenDialogError library.executable_picker_failed': "SelectImageFile never answers it: only SelectGameExecutable runs CrossOver's picker",
  'modals.librarySetupFolderUnsuitable settings.library_create_failed': 'ProposeLibraryPath never answers it: only SetupLibrary creates the folder',
  'games.watchlistLoadFailed watchlist.save_failed': 'List, Alerts and StatusOf answer no error: only a transport failure reaches the load toast',
};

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

  it('reads the callers: the emulator prompts, the image dialog, the properties dialog and its compatibility switch, the status dialog, the emulators card, the game page, the library, the catalog, the installed screen, the downloads, the game menu, the library dialogs, the stores, the external-library import, the search panel, the notes, the overlay, the statistics lists and Big Picture', () => {
    expect(callers.map(([path]) => path).sort()).toEqual([
      '../bigpicture/components/gameScreen.svelte.ts',
      '../bigpicture/components/HomePage.svelte',
      '../bigpicture/components/LibrarySetup.svelte',
      '../bigpicture/components/RandomGamePicker.svelte',
      '../components/AchievementsCard.svelte',
      '../components/AddImageModal.svelte',
      '../components/BiosNeededModal.svelte',
      '../components/CollectionModal.svelte',
      '../components/EmulatorBusyModal.svelte',
      '../components/EmulatorNeededModal.svelte',
      '../components/GameProfiles.svelte',
      '../components/GameSaves.svelte',
      '../components/GameQuickMenu.svelte',
      '../components/GamePropertiesModal.svelte',
      '../components/GameStatusModal.svelte',
      '../components/GameTagsModal.svelte',
      '../components/RandomGameModal.svelte',
      '../components/LibrarySetupModal.svelte',
      '../components/SourcesNoticeModal.svelte',
      '../components/installDialog.svelte.ts',
      '../game/actions/executable.ts',
      '../game/compatSwitch.svelte.ts',
      '../stores/collections.ts',
      '../stores/completionHints.ts',
      '../stores/pendingLaunch.ts',
      '../stores/screenshots.ts',
      '../stores/watchlist.ts',
      './extlibSummary.ts',
      '../search/overlay.ts',
      '../../routes/game/GameNotes.svelte',
      '../../routes/game/GameScreenshots.svelte',
      '../stores/network.ts',
      '../../routes/settings/NetworkSettingsCard.svelte',
      '../../routes/stats/StatsSessions.svelte',
      '../../routes/stats/StatsUnlocks.svelte',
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
      '../../routes/settings/GeneralTab.svelte',
      '../../routes/settings/LibraryFoldersRow.svelte',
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
        'saves.listFailed',
        'saves.folderFailed',
        'screenshots.loadError',
        'screenshots.actionError',
        'screenshots.openFolderError',
      ]),
    );
    expect(clauses).toEqual(expect.arrayContaining(['emulators.save_failed', 'emulators.windows_program', 'library.no_executable']));
  });

  // A late answer arrives after its surface is gone: each of the four emulator dialogs, the status
  // dialog and the game page says it naming its target; where the target's name may be missing, the
  // plain action stands in (lateGameErrorText).
  it('reads the late toasts, each with an action that names its target or its plain stand-in', () => {
    expect(lateActions).toEqual(
      [
        'emul.addFailedFor',
        'emul.biosOpenFailedFor',
        'emul.busyCloseFailed',
        'emul.coverFailedFor',
        'emul.openSiteFailedFor',
        'emul.imageSaveFailedFor',
        'emul.saveFailedFor',
        'games.addToLibraryFailedFor',
        'games.errorPlayFailed',
        'games.errorPlayFailedFor',
        'games.errorStopFailed',
        'games.errorStopFailedFor',
        'games.favoriteAddFailedFor',
        'games.favoriteRemoveFailedFor',
        'games.steamFailed',
        'games.hideFailedFor',
        'games.installedAddFailedFor',
        'games.installedAddGameError',
        'games.installedChooseExeFailedFor',
        'games.notesSaveError',
        'games.shortcutCreateFailedFor',
        'games.shortcutRemoveFailedFor',
        'games.steamAddFailedFor',
        'games.steamRemoveFailedFor',
        'library.menuFolderFailedFor',
        'library.menuSavesFailedFor',
        'modals.gameStatusDateFailedFor',
        'modals.gameStatusFailedFor',
        'modals.gameStatusUpdateFailed',
        'settings.extlibFailed',
        'games.unwatchFailed',
        'games.unwatchFailedFor',
        'games.watchAlertDismissFailed',
        'games.watchAlertDismissFailedFor',
        'games.watchAlertsDismissFailed',
        'games.watchAlertsDismissFailedFor',
        'games.watchFailed',
        'games.watchFailedFor',
        'games.watchlistLoadFailed',
      ].sort(),
    );
  });

  // A reason that says the action again ("Could not launch X: could not start the game") is said once: the
  // action alone, by the table in errors.ts. Every action meets each code its method can answer, ru and en.
  for (const lang of ['ru', 'en'] as const) {
    it(`${lang}: no reason says its action again`, () => {
      locale.set(lang);
      const wrong: string[] = [];
      for (const [path, source] of callers) {
        const codes = answers(path);
        for (const [compose, calls] of [[actionErrorText, ACTION_CALLS], [lateErrorText, LATE_CALLS]] as const) {
          for (const key of new Set(calls.flatMap((call) => keysIn(source, call)))) {
            const action = msg(key as MessageKey, NAMES);
            for (const code of codes) {
              const reason = msg(code as MessageKey);
              const text = compose(failure(code), action);
              const both = text !== action && text !== reason;
              if (both && sayTwice(action, reason) && !(`${key} ${code}` in APART)) wrong.push(`${key} × ${code}: ${text}`);
            }
          }
        }
      }
      expect(wrong).toEqual([]);
    });
  }

  it('finds a reason that says its action again, whatever words the action takes', () => {
    locale.set('ru');
    expect(sayTwice(msg('games.errorPlayFailedFor', NAMES), msg('library.launch_failed'))).toBe(true);
    expect(sayTwice(msg('games.watchFailedFor', NAMES), msg('watchlist.save_failed'))).toBe(true);
    expect(sayTwice(msg('games.errorPlayFailedFor', NAMES), msg('library.runtime_failed'))).toBe(false);
    expect(sayTwice(msg('modals.propertiesExeSaveFailed'), msg('library.no_executable'))).toBe(false);
    locale.set('en');
    expect(sayTwice(msg('games.watchFailedFor', NAMES), msg('watchlist.save_failed'))).toBe(true);
    expect(sayTwice(msg('library.menuSavesFailedFor', NAMES), msg('library.saves_path_unavailable'))).toBe(false);
  });

  it('keeps each pair that shares words but says why in use', () => {
    const met = new Set<string>();
    for (const lang of ['ru', 'en'] as const) {
      locale.set(lang);
      for (const [path, source] of callers) {
        for (const key of new Set([...ACTION_CALLS, ...LATE_CALLS].flatMap((call) => keysIn(source, call)))) {
          for (const code of answers(path)) if (sayTwice(msg(key as MessageKey, NAMES), msg(code as MessageKey))) met.add(`${key} ${code}`);
        }
      }
    }
    expect(Object.keys(APART).filter((pair) => !met.has(pair))).toEqual([]);
  });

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
          if (/\.[.:]/.test(text)) wrong.push(`periods: ${text}`);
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
      for (const [path, source] of callers) {
        for (const key of new Set(LATE_CALLS.flatMap((call) => keysIn(source, call)))) {
          const action = msg(key as MessageKey, NAMES);
          for (const code of answers(path)) {
            const reason = msg(code as MessageKey);
            const text = lateErrorText(failure(code), action);
            const parts = text.split(/[.:]\s+/).map(normal);
            if (!text.startsWith(action.replace(/\.$/, ''))) wrong.push(`action not first: ${text}`);
            if (parts.filter((part) => part === normal(action)).length !== 1) wrong.push(`action not said once: ${text}`);
            if (new Set(parts).size !== parts.length) wrong.push(`repeats: ${text}`);
            if (colons(text) > 1) wrong.push(`colons: ${text}`);
            if (capitalAfterColon(text)) wrong.push(`capital after a colon: ${text}`);
            if (/\.[.:]/.test(text)) wrong.push(`periods: ${text}`);
            if (restates(code, action) ? text !== action : !normal(text).includes(normal(reason))) wrong.push(`reason lost: ${text}`);
          }
        }
      }
      expect(wrong).toEqual([]);
    });
  }

  it.each([
    ['ru', 'emulators.save_failed', 'emul.saveFailed', 'Не удалось сохранить путь к эмулятору: настройки лаунчера не записались'],
    ['en', 'emulators.save_failed', 'emul.saveFailed', 'Could not save the emulator path. The launcher settings could not be written'],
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
