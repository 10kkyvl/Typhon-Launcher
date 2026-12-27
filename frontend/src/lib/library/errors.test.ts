import { afterEach, describe, expect, it, vi } from 'vitest';
import { hasMessage, locale, msg, type MessageKey } from '../i18n';
import { errEmulators } from '../i18n/catalog/ru/errEmulators';
import { errLibrary } from '../i18n/catalog/ru/errLibrary';
import { actionErrorText, composed, isClauseCode, lateErrorText, lateGameErrorText } from './errors';
import { goSources } from '../testing/sources';

// Clause words the catalog does not hold yet: a lower-case reason with a sentence ending inside, and
// one that only ends with a period.
const SHAPES: Record<string, string> = {
  'emulators.shape_inner_period': 'путь не задан. Выберите файл ещё раз',
  'emulators.shape_trailing_period': 'путь не задан.',
};
vi.mock('../i18n', async (importOriginal) => {
  const real = await importOriginal<typeof import('../i18n')>();
  return {
    ...real,
    hasMessage: (key: string): key is MessageKey => key in SHAPES || real.hasMessage(key),
    msg: (key: MessageKey, params?: Parameters<typeof real.msg>[1]) => SHAPES[key] ?? real.msg(key, params),
  };
});

afterEach(() => locale.set('ru'));

// Go's codes of the two domains, with their Russian words (errLibrary also holds other domains').
const words: Record<string, string> = { ...errLibrary, ...errEmulators };
const goCodes = Object.keys(words).filter((key) => /^(library|emulators)\./.test(key));
// A proper name may open a clause: "CrossOver не установлен".
const opensLowerCase = (text: string) => /^(\p{Ll}|CrossOver )/u.test(text);

// The words above are the catalog's; Go is the side that declares the codes. Both must name the same set.
const declared = new Set<string>();
for (const text of Object.values(goSources)) {
  for (const found of text.matchAll(/(?:uierr\.(?:New|Wrap)\(|noteLaunchFailureLocked\([^,]+,)\s*"((?:library|emulators)\.[a-z0-9_]+)"/g)) declared.add(found[1]);
}

describe('the codes of library and emulators', () => {
  it('have words for every code Go declares, and no words for a code Go does not', () => {
    expect(declared.size).toBeGreaterThan(30);
    expect([...declared].filter((code) => !(code in words))).toEqual([]);
    expect(goCodes.filter((code) => !declared.has(code))).toEqual([]);
  });
});

describe('isClauseCode', () => {
  it('finds the codes it sorts', () => {
    expect(goCodes.length).toBeGreaterThan(60);
    expect(goCodes).toEqual(expect.arrayContaining(['emulators.not_exe', 'emulators.already_running', 'library.game_not_found']));
  });

  it("calls a library or emulator code a clause exactly when its Russian words are one", () => {
    const wrong = goCodes.filter((code) => isClauseCode(code) !== opensLowerCase(words[code]));
    expect(wrong).toEqual([]);
  });

  it('says the emulator reasons that are whole sentences alone', () => {
    expect(goCodes.filter((code) => code.startsWith('emulators.') && !isClauseCode(code)).sort()).toEqual([
      'emulators.already_running',
      'emulators.bios_dir_unknown',
      'emulators.bios_missing',
      'emulators.pkg_installing',
      'emulators.pkg_invalid',
    ]);
  });

  it('calls every code Go declares for the settings, screenshots, overlay, achievements and external-library import a clause, and its Russian words are one', () => {
    const codes = new Set<string>();
    for (const text of Object.values(goSources)) {
      for (const found of text.matchAll(/(?:uierr\.(?:New|Wrap)\(\s*|=\s*)"((?:settings|screenshots|overlay|achievements|extlib)\.[a-z0-9_]+)"/g)) codes.add(found[1]);
    }
    const worded = [...codes].filter((code) => hasMessage(code));
    expect(worded).toEqual(
      expect.arrayContaining([
        'settings.library_path_root',
        'screenshots.no_library',
        'overlay.hotkey_unavailable',
        'achievements.store_broken',
        'extlib.busy',
        'extlib.not_started',
        'extlib.unsupported',
      ]),
    );
    expect(worded.filter((code) => !isClauseCode(code) || !opensLowerCase(msg(code as MessageKey)))).toEqual([]);
  });

  it('takes no other domain for a clause', () => {
    expect(isClauseCode('wrappers.running')).toBe(false);
    expect(isClauseCode('steam.running')).toBe(false);
    expect(isClauseCode('')).toBe(false);
  });
});

describe('actionErrorText', () => {
  const failure = (code: string) => new Error(`typhon:${code}: detail`);

  it('says a clause after the action', () => {
    expect(actionErrorText(failure('emulators.not_exe'), msg('emul.saveFailed'))).toBe(
      msg('common.failedReason', { action: msg('emul.saveFailed'), reason: msg('emulators.not_exe') }),
    );
  });

  it('says a reason that opens with a capital as its own sentence after the action', () => {
    locale.set('en');
    expect(actionErrorText(failure('emulators.not_exe'), msg('emul.saveFailed'))).toBe('Could not save the emulator path. An emulator executable (.exe) is required');
    locale.set('ru');
    expect(actionErrorText(failure('library.crossover_unavailable'), msg('emul.saveFailed'))).toBe(
      'Не удалось сохранить путь к эмулятору. CrossOver не установлен или недоступен',
    );
  });

  it('says a lower-case reason with a sentence ending inside as its own sentence, one with only a final period after a colon', () => {
    expect(actionErrorText(failure('emulators.shape_inner_period'), msg('emul.saveFailed'))).toBe(
      'Не удалось сохранить путь к эмулятору. Путь не задан. Выберите файл ещё раз',
    );
    expect(actionErrorText(failure('emulators.shape_trailing_period'), msg('emul.saveFailed'))).toBe('Не удалось сохранить путь к эмулятору: путь не задан.');
  });

  // Big Picture's actions end with a period: a clause after a colon does not keep it.
  it('drops the period that ends the action before a colon', () => {
    expect(actionErrorText(failure('library.executable_missing'), msg('bp.game.launchFailed'))).toBe('Не удалось запустить игру: исполняемый файл больше не существует');
  });

  it.each(['ru', 'en'] as const)('shows the desktop conflict and the remedy once in %s', (lang) => {
    locale.set(lang);
    expect(actionErrorText(failure('library.shortcut_occupied'), msg('modals.profilesShortcutFailed'))).toBe(msg('library.shortcut_occupied'));
  });

  it('says a sentence alone', () => {
    expect(actionErrorText(failure('emulators.already_running'), msg('emul.saveFailed'))).toBe(msg('emulators.already_running'));
    expect(actionErrorText(failure('wrappers.running'), msg('emul.saveFailed'))).toBe(msg('wrappers.running'));
  });

  it('falls to the action for a code with no words and for an error with no code', () => {
    expect(actionErrorText(failure('emulators.not_found'), msg('emul.saveFailed'))).toBe(msg('emul.saveFailed'));
    expect(actionErrorText(new Error('disk'), msg('emul.saveFailed'))).toBe(msg('emul.saveFailed'));
  });
});

describe('lateErrorText', () => {
  const failure = (code: string) => new Error(`typhon:${code}: detail`);

  it('says a sentence code after the action, which names the target', () => {
    locale.set('en');
    expect(lateErrorText(failure('emulators.bios_dir_unknown'), msg('emul.biosOpenFailedFor', { emulator: 'PCSX2' }))).toBe(
      'Could not open the BIOS folder of PCSX2. The BIOS folder of this emulator could not be determined',
    );
    locale.set('ru');
    expect(lateErrorText(failure('emulators.already_running'), msg('emul.saveFailedFor', { emulator: 'PCSX2' }))).toBe(
      'Не удалось указать эмулятор PCSX2. Эмулятор уже открыт: закройте его, чтобы запустить игру',
    );
  });

  it("says another domain's sentence after the action too", () => {
    expect(lateErrorText(failure('wrappers.running'), msg('emul.addFailedFor', { title: 'Okami' }))).toBe(
      msg('common.failedReasonSentence', { action: msg('emul.addFailedFor', { title: 'Okami' }), reason: msg('wrappers.running') }),
    );
  });

  it('says a clause code as actionErrorText does', () => {
    const action = msg('emul.saveFailedFor', { emulator: 'PCSX2' });
    expect(lateErrorText(failure('emulators.not_exe'), action)).toBe('Не удалось указать эмулятор PCSX2: нужен исполняемый файл эмулятора (.exe)');
    expect(lateErrorText(failure('emulators.shape_inner_period'), action)).toBe('Не удалось указать эмулятор PCSX2. Путь не задан. Выберите файл ещё раз');
  });

  it('says the action alone for a reason that says the same, a code with no words and an error with no code', () => {
    expect(composed(msg('emul.saveFailed'), 'не удалось сохранить путь к эмулятору.')).toBe(msg('emul.saveFailed'));
    expect(lateErrorText(failure('emulators.not_found'), msg('emul.saveFailedFor', { emulator: 'PCSX2' }))).toBe(msg('emul.saveFailedFor', { emulator: 'PCSX2' }));
    expect(lateErrorText(new Error('disk'), msg('emul.saveFailedFor', { emulator: 'PCSX2' }))).toBe(msg('emul.saveFailedFor', { emulator: 'PCSX2' }));
  });
});

describe('a reason that only says its action again', () => {
  const failure = (code: string) => new Error(`typhon:${code}: detail`);

  it.each(['ru', 'en'] as const)('%s: a game that did not start, after a launch, is said once', (lang) => {
    locale.set(lang);
    const launches = [msg('games.errorPlayFailed'), msg('games.errorPlayFailedFor', { title: 'Okami' }), msg('bp.game.launchFailed')];
    for (const action of launches) {
      expect(actionErrorText(failure('library.launch_failed'), action)).toBe(action);
      expect(lateErrorText(failure('library.launch_failed'), action)).toBe(action);
    }
  });

  it.each(['ru', 'en'] as const)('%s: a watch list that was not saved, after adding to it or taking off it, is said once', (lang) => {
    locale.set(lang);
    for (const action of [msg('games.watchFailedFor', { title: 'Okami' }), msg('games.unwatchFailed')]) {
      expect(lateErrorText(failure('watchlist.save_failed'), action)).toBe(action);
    }
  });

  it('keeps the reason after an action it does not say again', () => {
    const dismiss = msg('games.watchAlertDismissFailedFor', { title: 'Okami' });
    expect(lateErrorText(failure('watchlist.save_failed'), dismiss)).toBe(msg('common.failedReason', { action: dismiss, reason: msg('watchlist.save_failed') }));
    const choose = msg('games.installedChooseExeFailedFor', { title: 'Okami' });
    expect(lateErrorText(failure('library.launch_failed'), choose)).toBe(msg('common.failedReason', { action: choose, reason: msg('library.launch_failed') }));
  });

  it("reads a title that holds other words as the game's name", () => {
    const action = msg('games.errorPlayFailedFor', { title: 'Не удалось запустить: Okami. Часть 2' });
    expect(lateErrorText(failure('library.launch_failed'), action)).toBe(action);
  });
});

describe('lateGameErrorText', () => {
  const failure = (code: string) => new Error(`typhon:${code}: detail`);

  it('names the game when its title is known', () => {
    expect(lateGameErrorText(failure('library.game_not_found'), 'Okami', 'modals.gameStatusFailedFor', 'modals.gameStatusUpdateFailed')).toBe(
      msg('common.failedReason', { action: msg('modals.gameStatusFailedFor', { title: 'Okami' }), reason: msg('library.game_not_found') }),
    );
  });

  it.each([
    ['empty', ''],
    ['missing', undefined],
    ['blank', '   '],
  ])('says the plain action, then the reason, for a %s title', (_, title) => {
    expect(lateGameErrorText(failure('library.game_not_found'), title, 'modals.gameStatusFailedFor', 'modals.gameStatusUpdateFailed')).toBe(
      msg('common.failedReason', { action: msg('modals.gameStatusUpdateFailed'), reason: msg('library.game_not_found') }),
    );
    expect(lateGameErrorText(new Error('disk'), title, 'modals.gameStatusFailedFor', 'modals.gameStatusUpdateFailed')).toBe(msg('modals.gameStatusUpdateFailed'));
  });

  it.each([
    ['ru', 'Не удалось запустить «Okami»: файлы игры сейчас обновляются или восстанавливаются, дождитесь окончания'],
    ['en', 'Could not launch "Okami". The game files are being updated or repaired. Wait until that finishes'],
  ] as const)('%s: says a launch refused while an update or a repair holds the game', (lang, expected) => {
    locale.set(lang);
    expect(lateGameErrorText(failure('library.updating'), 'Okami', 'games.errorPlayFailedFor', 'games.errorPlayFailed')).toBe(expected);
  });

  it('says the title as it is written, trimmed', () => {
    expect(lateGameErrorText(new Error('disk'), '  Okami ', 'games.errorPlayFailedFor', 'games.errorPlayFailed')).toBe(msg('games.errorPlayFailedFor', { title: 'Okami' }));
  });
});
