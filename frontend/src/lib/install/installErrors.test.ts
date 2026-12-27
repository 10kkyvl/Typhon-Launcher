import { describe, expect, it } from 'vitest';
import { locale, msg } from '../i18n';
import { canRetryInstall, installErrorText, needsInteractiveInstall } from './installErrors';

describe('installer refusals', () => {
  it('asks for a manual install when the wizard refused silent mode', () => {
    const err = 'typhon:install.installer_needs_interactive: установщик не поддерживает тихую установку: код 1 (установщик не смог запуститься)';
    expect(needsInteractiveInstall(err)).toBe(true);
    expect(installErrorText(err)).toBe('установщик не поддерживает тихую установку: установите игру вручную');
  });

  it('keeps an ordinary failure on retry', () => {
    expect(needsInteractiveInstall('typhon:install.installer_failed: установщик завершился с ошибкой: код 4')).toBe(false);
    expect(needsInteractiveInstall('')).toBe(false);
    expect(needsInteractiveInstall(undefined)).toBe(false);
  });

  it('explains why a download cannot start during a library move', () => {
    const err = 'typhon:download.library_moving: the library is moving';
    expect(installErrorText(err)).toBe('дождитесь окончания переноса библиотеки и попробуйте ещё раз');
    locale.set('en');
    try {
      expect(installErrorText(err)).toBe('Wait for the library to finish moving, then try again');
    } finally {
      locale.set('ru');
    }
  });

  it('maps both seeding stop failures to the same text', () => {
    const expected = 'не удалось остановить раздачу перед удалением';
    expect(installErrorText('typhon:install.remove_seeding: не удалось остановить раздачу: x')).toBe(expected);
    expect(installErrorText('typhon:download.seeding: не удалось остановить раздачу: x')).toBe(expected);
  });

  it('names an interrupted install instead of the fallback', () => {
    expect(installErrorText('typhon:install.interrupted: установка была прервана')).toBe('установка была прервана');
  });

  it('names an unreadable install folder instead of the fallback', () => {
    expect(installErrorText('typhon:install.dest_unreadable: не удалось проверить папку установки: E:\\Games: access denied')).toBe(
      'не удалось проверить папку установки',
    );
  });

  // The detail of install.dest_not_empty is the bare folder Go suggests (internal/install/discard.go).
  it.each([
    ['a colon', '/Games/Doom: Eternal'],
    ['spaces', '/Games/Doom 2'],
    ['Cyrillic', '/Игры/Дум'],
    ['a trailing separator', 'E:\\Games\\Doom\\'],
    ['a drive root', 'C:\\'],
    ['a UNC path', '\\\\server\\share\\Games\\Doom (2)'],
  ])('says the suggested folder with %s as Go sent it', (_, path) => {
    expect(installErrorText(`typhon:install.dest_not_empty: ${path}`)).toBe(msg('errInstall.installDestNotEmptyAt', { path }));
  });

  it('says the folder of a refusal joined with another error, without the other one', () => {
    expect(installErrorText('typhon:install.dest_not_empty: /games/Doom (2)\nsource folder gone')).toBe(
      msg('errInstall.installDestNotEmptyAt', { path: '/games/Doom (2)' }),
    );
  });

  it('says the plain words when the busy folder error has no suggestion', () => {
    expect(installErrorText('typhon:install.dest_not_empty: ')).toBe(msg('errInstall.installDestNotEmpty'));
  });

  it('says the plain words, not a sentence as a folder, for a record saved by an older launcher', () => {
    const saved = 'typhon:install.dest_not_empty: папка установки уже существует и не пуста: выберите подпапку, например E:\\Games\\Doom 2';
    expect(installErrorText(saved)).toBe(msg('errInstall.installDestNotEmpty'));
  });
});

describe('a removal that went through with something left behind', () => {
  it('says the removal with leftovers for a cause with no words of its own', () => {
    expect(installErrorText('typhon:install.removed_with_leftovers: delete download d1: disk busy')).toBe(
      msg('errInstall.installRemovedWithLeftovers'),
    );
    expect(installErrorText('typhon:install.removed_with_leftovers: delete download d1: typhon:nope.unknown: x')).toBe(
      msg('errInstall.installRemovedWithLeftovers'),
    );
  });

  it('says what was left by the cause when the cause has words, as before the outer code', () => {
    expect(installErrorText(new Error('typhon:install.removed_with_leftovers: delete download d1: disk busy\ntyphon:download.cleanup_in_use: x'))).toBe(
      msg('errInstall.downloadCleanupInUse'),
    );
    expect(installErrorText('typhon:install.removed_with_leftovers: delete download d1: typhon:download.cleanup_in_use: x')).toBe(
      msg('errInstall.downloadCleanupInUse'),
    );
  });
});

describe('console image refusals', () => {
  it.each([
    ['install.image_not_found', 'в загрузке не найден образ игры для этой консоли'],
    ['install.image_ambiguous', 'в загрузке лежат образы разных игр, выбрать один автоматически нельзя'],
    ['install.image_options_invalid', 'неверные данные для установки образа игры'],
    ['install.image_destination', 'образ игры ставится только в папку Consoles каталога игр'],
    ['library.cover_invalid', 'обложка должна быть адресом http или https'],
    ['library.image_outside_dir', 'образ игры лежит вне папки установки'],
    ['library.already_added', 'эта игра уже добавлена'],
  ])('names %s instead of the fallback', (code, text) => {
    expect(installErrorText(`typhon:${code}: x`)).toBe(text);
  });

  it('keeps a failed image on retry, not on a manual install', () => {
    expect(needsInteractiveInstall('typhon:install.image_ambiguous: x')).toBe(false);
  });
});

describe('image install records', () => {
  it('does not offer a retry for a game that is already in the library', () => {
    expect(canRetryInstall('typhon:library.already_added: эта игра уже добавлена: X')).toBe(false);
    expect(installErrorText('typhon:library.already_added: x')).toBe('эта игра уже добавлена');
  });

  it('keeps the retry for an unreadable image list and names the reason', () => {
    const err = 'typhon:install.image_unreadable: x';
    expect(canRetryInstall(err)).toBe(true);
    expect(installErrorText(err)).toBe('не удалось прочитать список файлов образа игры (.cue или .m3u), файл повреждён');
  });

  it('names a release of another game and the way to add a downloaded image, without a retry', () => {
    const err = 'typhon:install.image_release_mismatch: release r-b is of game game-b, the request names game-a';
    expect(canRetryInstall(err)).toBe(false);
    try {
      for (const language of ['ru', 'en'] as const) {
        locale.set(language);
        const text = installErrorText(err);
        expect(text).toBe(msg('errInstall.installImageReleaseMismatch'));
        expect(text).toContain(msg('ui.installed'));
        expect(text).toContain(msg('emul.addButton'));
      }
    } finally {
      locale.set('ru');
    }
  });

  it('keeps the retry for ordinary failures', () => {
    expect(canRetryInstall('typhon:install.image_not_found: x')).toBe(true);
    expect(canRetryInstall('')).toBe(true);
  });
});
