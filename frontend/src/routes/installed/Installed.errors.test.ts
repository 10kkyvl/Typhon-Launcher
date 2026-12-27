import { describe, expect, it } from 'vitest';
import page from './Installed.svelte?raw';
import addGame from './InstalledAddGame.svelte?raw';
import list from './InstalledList.svelte?raw';
import game from './installedGame.ts?raw';
// The row's and the game page's executable pick (InstalledList's chooseExecutable calls it).
import pick from '../../lib/game/actions/executable.ts?raw';

const screen = import.meta.glob<string>(['./*.svelte', './*.ts', '!./*.test.ts'], { query: '?raw', import: 'default', eager: true });

describe('Installed error toasts', () => {
  it('reads every file of the page', () => {
    expect(Object.keys(screen).sort()).toEqual([
      './Installed.svelte',
      './InstalledAddGame.svelte',
      './InstalledGrid.svelte',
      './InstalledList.svelte',
      './InstalledStorage.svelte',
      './InstalledToolbar.svelte',
      './installedGame.ts',
    ]);
  });

  it.each(Object.entries(screen))('%s never shows the raw backend error message to the user', (_name, source) => {
    expect(source).not.toMatch(/err\.message/);
    expect(source).not.toMatch(/instanceof Error/);
  });

  const sites: Array<{ name: string; source: string; snippet: string }> = [
    {
      name: 'submitAdd',
      source: addGame,
      snippet: 'failure = ABOUT_THE_FILE.has(errorCode(err)) ? libraryErrorText(err, action) : actionErrorText(err, action);',
    },
    {
      name: 'submitAdd, answered late',
      source: addGame,
      snippet: "toast(lateGameErrorText(err, title || titleFromPath(executable), 'games.installedAddFailedFor', 'games.installedAddGameError'), 'danger');",
    },
    { name: 'play', source: game, snippet: "toast(lateErrorText(err, msg('games.errorPlayFailedFor', { title: game.title })), 'danger');" },
    { name: 'findGames', source: page, snippet: "toast(sourceErrorText(err, msg('games.installedScanError')), 'danger');" },
    {
      name: 'chooseExecutable',
      source: list,
      snippet: 'return pickExecutable(game, by);',
    },
    {
      name: 'pickExecutable',
      source: pick,
      snippet: "toast(lateErrorText(err, msg('games.installedChooseExeFailedFor', { title: game.title })), 'danger');",
    },
  ];

  it.each(sites)('$name resolves the error through a translated catalog lookup, not raw text', ({ source, snippet }) => {
    expect(source).toContain(snippet);
  });
});
