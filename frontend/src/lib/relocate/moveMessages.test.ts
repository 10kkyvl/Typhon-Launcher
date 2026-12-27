import { describe, expect, it } from 'vitest';
import { msg } from '../i18n';
import { moveErrorText } from './moveMessages';

describe('moveErrorText', () => {
  it('keeps the downloads refusal after retry exhaustion', () => {
    const text = moveErrorText('typhon:relocate.retries_exhausted: typhon:download.repoint_same_path: detail');
    expect(text).toContain(msg('transfers.moveErrRetriesExhausted'));
    expect(text).toContain(msg('transfers.moveErrDownloadsSamePath'));
  });

  it.each([
    ['game-id-123: typhon:relocate.game_running: игра сейчас запущена', 'Игра запущена'],
    ['game-id-123: typhon:relocate.updating: для игры выполняется обновление', 'выполняется обновление'],
    ['game-id-123: typhon:relocate.installing: для игры выполняется установка', 'идёт установка'],
    ['game-id-123: typhon:relocate.downloading: для игры идёт загрузка', 'идёт загрузка'],
    ['game-id-123: typhon:relocate.already_running: перенос уже выполняется', 'уже выполняется'],
    ['D:\\Games\\Foo: typhon:relocate.target_not_empty: целевой каталог не пуст', 'не пуста'],
    ['typhon:relocate.same_location: игра уже лежит в этой папке', 'уже лежит в этой папке'],
    ['typhon:relocate.target_inside_source: целевой каталог внутри исходного', 'внутри исходной'],
    ['typhon:relocate.source_inside_target: исходный каталог внутри целевого', 'внутри целевой'],
    ['typhon:relocate.target_is_drive_root: корень диска D:\\', 'корень диска'],
    ['typhon:relocate.free_space_unknown: stat D:\\: access denied', 'свободное место'],
    ['typhon:relocate.not_enough_space: нужно 500 байт, доступно 100', 'Недостаточно места'],
    ['typhon:relocate.verify_failed: checksum mismatch', 'Проверка перенесённых файлов не прошла'],
    ['game-id-123: typhon:relocate.no_install_dir: у игры не задан каталог установки', 'не задан каталог установки'],
    ['typhon:relocate.source_changed: исходная папка изменилась', 'изменилась после сбоя'],
    ['typhon:relocate.source_unverifiable: нет манифеста', 'не изменилась'],
    ['typhon:relocate.source_damaged: missing', 'Обе папки сохранены'],
    ['typhon:relocate.game_removed: игра удалена', 'удалена из библиотеки'],
    ['typhon:relocate.retries_exhausted: boom', 'нескольких попыток'],
    ['D:\\Games\\Foo\\game.exe: typhon:library.executable_outside: вне каталога', 'вне папки игры'],
    ['typhon:library.relocating: игра переносится', 'уже переносится'],
  ])('translates %s', (raw, expected) => {
    expect(moveErrorText(new Error(raw))).toContain(expected);
  });

  // The move's last step repoints the game in the library; a library that could not read its files at
  // start refuses that save, and the player has to restart, not retry the move.
  it('says the library files could not be read when the last step is refused for it', () => {
    const err = new Error('relocate game-id-123: typhon:library.state_unreadable: library not saved, its files could not be read');
    expect(moveErrorText(err, 'Не удалось перенести')).toBe(msg('library.state_unreadable'));
  });

  // A library move hands the downloads folder to internal/download Repoint, whose codes are the download
  // package's; the move says them with its own words.
  it.each([
    ['download.repoint_no_path', 'transfers.moveErrInvalidPath'],
    ['download.repoint_same_path', 'transfers.moveErrDownloadsSamePath'],
    ['download.repoint_nested', 'transfers.moveErrDownloadsNested'],
    ['download.repoint_active', 'transfers.moveErrDownloadsBusy'],
    ['download.repoint_verify_failed', 'transfers.moveErrVerifyFailed'],
    ['download.repoint_not_dir', 'transfers.moveErrDownloadsNotFolder'],
    ['download.repoint_non_regular', 'transfers.moveErrDownloadsUnsupportedFile'],
    ['download.repoint_old_root_left', 'transfers.moveErrDownloadsOldFolderLeft'],
    ['download.repoint_target_not_dir', 'transfers.moveErrDownloadsTargetIsFile'],
  ] as const)('says the words of the downloads folder refusal %s', (code, key) => {
    expect(moveErrorText(new Error(`/Games/Downloads: typhon:${code}: detail`), 'fallback')).toBe(msg(key));
  });

  it('falls back when the backend text carries no code', () => {
    expect(moveErrorText(new Error('игра сейчас запущена'), 'Не удалось перенести')).toBe(
      'Не удалось перенести',
    );
  });

  it('falls back for an unknown error', () => {
    expect(moveErrorText(new Error('something unexpected'), 'Не удалось перенести')).toBe('Не удалось перенести');
  });

  it('falls back for an empty message', () => {
    expect(moveErrorText(new Error(''), 'Резервный текст')).toBe('Резервный текст');
  });

  it('accepts a raw string message', () => {
    expect(moveErrorText('typhon:relocate.already_running: перенос уже выполняется')).toBe(
      'Перенос уже выполняется',
    );
  });

  it('falls back when there is nothing to read', () => {
    expect(moveErrorText(undefined, 'Резервный текст')).toBe('Резервный текст');
  });
});
