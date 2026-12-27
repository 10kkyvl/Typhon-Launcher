import { render } from 'svelte/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../lib/testing/dom')).wailsRuntime());
vi.mock('../lib/services/backend', () => ({ inWails: false }));
vi.mock('../lib/stores/settings', async () => {
  const { writable } = await import('svelte/store');
  return { settings: writable({ accountSync: true }) };
});

import Downloads from './downloads/Downloads.svelte';
import Friends from './friends/Friends.svelte';
import Installed from './installed/Installed.svelte';
import Library from './library/Library.svelte';
import Sources from './sources/Sources.svelte';
import { msg } from '../lib/i18n';
import { downloads } from '../lib/stores/downloads';
import { libraryGames, libraryLoaded } from '../lib/stores/library';
import { friendsLoaded, friendsPage } from '../lib/stores/social';
import { sources, sourcesLoaded } from '../lib/stores/sources';
import { installedView, libraryView } from '../lib/stores/ui';
import { authState } from '../lib/stores/user';
import type { Download } from '../lib/services/downloads';
import type { LibraryGame } from '../lib/services/library';
import type { FriendView } from '../lib/services/social';
import type { Source } from '../lib/services/sources';

// A list of rows, each with its own menu button: a screen reader user moving through the buttons must
// hear whose menu each one opens, not the same "Menu" a dozen times.

// The accessible names of the menu buttons a page renders (they carry aria-haspopup="menu").
function menuButtonNames(html: string): string[] {
  return [...html.matchAll(/<button\b[^>]*aria-haspopup="menu"[^>]*>/g)].map((m) => /aria-label="([^"]*)"/.exec(m[0])?.[1] ?? '');
}

const unescape = (text: string) => text.replaceAll('&quot;', '"').replaceAll('&amp;', '&').replaceAll('&lt;', '<');

/**
 * The named region a page renders for `name` (a <section> named by its heading) and the page without
 * it: a game can have a menu button in each, and a screen reader tells the two apart by the region.
 */
function splitRegion(html: string, name: string): { region: string; rest: string } {
  const heading = new RegExp(`<h2[^>]*id="([^"]+)"[^>]*>${name}</h2>`).exec(html);
  expect(heading, `a heading "${name}" with an id`).not.toBeNull();
  const open = new RegExp(`<section[^>]*aria-labelledby="${heading?.[1]}"[^>]*>`).exec(html);
  expect(open, `a section named by "${name}"`).not.toBeNull();
  const start = open?.index ?? 0;
  const end = html.indexOf('</section>', start) + '</section>'.length;
  return { region: html.slice(start, end), rest: html.slice(0, start) + html.slice(end) };
}

// One menu button per subject, its name the row's own message with the subject in it.
function expectNamed(names: string[], message: (subject: string) => string, subjects: string[]) {
  for (const subject of subjects) {
    const named = names.filter((name) => name.includes(subject));
    expect(named, `${subject} in ${JSON.stringify(names)}`).toEqual([message(subject)]);
  }
}

afterEach(() => {
  downloads.set([]);
  libraryGames.set([]);
  libraryLoaded.set(false);
  libraryView.set('grid');
  installedView.set('list');
  friendsPage.set({ friends: [], incoming: [], outgoing: [] });
  friendsLoaded.set(false);
  sources.set([]);
  sourcesLoaded.set(false);
  authState.set('bootstrapping');
});

describe('row menu buttons name their row', () => {
  it('Downloads: each queued download', () => {
    downloads.set(
      ['Hollow Knight', 'Celeste'].map(
        (name, i) => ({ id: `q${i}`, name, status: 'queued', progress: 0, downloaded: 0, total: 1, files: [], origin: {} }) as unknown as Download,
      ),
    );

    const names = menuButtonNames(render(Downloads, { props: {} }).body).map(unescape);

    expectNamed(names, (name) => msg('transfers.downloadsQueueActionsFor', { name }), ['Hollow Knight', 'Celeste']);
  });

  it('Sources: each source', () => {
    sourcesLoaded.set(true);
    sources.set(
      ['Main feed', 'Mirror'].map(
        (name, i) =>
          ({ id: `s${i}`, name, type: 'json', url: 'https://example.invalid/feed.json', enabled: true, status: 'active', health: 'healthy', lastUpdatedAt: null, lastError: '', fingerprint: '', feedVersion: 1, entries: 0, invalid: 0, matched: 0, review: 0, unmatched: 0, createdAt: '' }) as unknown as Source,
      ),
    );

    const names = menuButtonNames(render(Sources, { props: {} }).body).map(unescape);

    expectNamed(names, (name) => msg('transfers.sourcesMenuFor', { name }), ['Main feed', 'Mirror']);
  });

  it.each(['list', 'grid'] as const)('Installed (%s): each installed game', (view) => {
    installedView.set(view);
    libraryLoaded.set(true);
    libraryGames.set(
      ['Hollow Knight', 'Celeste'].map(
        (title, i) => ({ id: `g${i}`, title, installDir: `C:\\Games\\${i}`, executable: 'game.exe', sizeBytes: 0, lastPlayed: null, uninstalled: false, tags: [] }) as unknown as LibraryGame,
      ),
    );

    const names = menuButtonNames(render(Installed, { props: {} }).body).map(unescape);

    expectNamed(names, (title) => msg('games.installedMenuFor', { title }), ['Hollow Knight', 'Celeste']);
  });

  it.each(['grid', 'list'] as const)('Library (%s): each game', (view) => {
    libraryView.set(view);
    libraryLoaded.set(true);
    libraryGames.set(
      ['Hollow Knight', 'Celeste'].map(
        (title, i) => ({ id: `g${i}`, title, installDir: `C:\\Games\\${i}`, executable: 'game.exe', sizeBytes: 0, lastPlayed: null, uninstalled: false, tags: [] }) as unknown as LibraryGame,
      ),
    );

    const names = menuButtonNames(render(Library, { props: {} }).body).map(unescape);

    expectNamed(names, (title) => msg('games.installedMenuFor', { title }), ['Hollow Knight', 'Celeste']);
  });

  // A game played lately has a capsule in the "Recent" row and a card or row in the list below, each
  // with its menu button: one per game in each named region, not two in one.
  it.each(['grid', 'list'] as const)('Library (%s) with recent games: each game once in "Recent" and once in the list', (view) => {
    libraryView.set(view);
    libraryLoaded.set(true);
    // The carousel shows the three played last; the row the rest.
    const titles = ['Hollow Knight', 'Celeste', 'Ori', 'Tunic', 'Hades'];
    libraryGames.set(
      titles.map(
        (title, i) => ({ id: `g${i}`, title, installDir: `C:\\Games\\${i}`, executable: 'game.exe', sizeBytes: 0, lastPlayed: `2026-11-0${9 - i}T10:00:00Z`, uninstalled: false, tags: [] }) as unknown as LibraryGame,
      ),
    );

    const { region, rest } = splitRegion(render(Library, { props: {} }).body, msg('games.recentLabel'));
    const menuFor = (title: string) => msg('games.installedMenuFor', { title });

    expectNamed(menuButtonNames(region).map(unescape), menuFor, ['Tunic', 'Hades']);
    expectNamed(menuButtonNames(rest).map(unescape), menuFor, titles);
  });

  it('Friends: each friend', () => {
    authState.set('authenticated');
    friendsPage.set({
      friends: [
        { id: 'u1', username: 'neo', displayName: 'Neo', avatarUrl: '' },
        { id: 'u2', username: 'trin', displayName: '', avatarUrl: '' },
      ] as FriendView[],
      incoming: [],
      outgoing: [],
    });
    friendsLoaded.set(true);

    const names = menuButtonNames(render(Friends, { props: {} }).body).map(unescape);

    expectNamed(names, (name) => msg('social.friendMenuFor', { name }), ['Neo', 'trin']);
  });
});
