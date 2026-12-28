import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import { get } from 'svelte/store';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { loadHandoff } from './lib/stores/handoff';
import type { Settings } from './lib/services/settings';
import { settings } from './lib/stores/settings';
import { currentTelemetryConsent } from './lib/stores/telemetryConsent';
import { authState, currentUser, enterAsGuest } from './lib/stores/user';
import { AppEvents } from './lib/events';
import { msg } from './lib/i18n';
import { navigate, resetHistory } from './lib/stores/router';
import { closeGameMenu, openGameMenu } from './lib/stores/gameMenu';
import { DEFAULT_CHOICES, libraryChoices } from './lib/stores/libraryPrefs';
import { closeSaveBackups, openSaveBackups } from './lib/stores/savebackup';
import { stubResizeObserver } from './lib/testing/resizeObserver';
import App from './App.svelte';

// The successor of a seamless restart, seen at the edge to Go: every store and service is the real
// one, and the runtime records every bound method the window calls. Go holds a successor's services
// back (handoffgate.Startup) until the old launcher has exited and only then sends
// launcher:handoff_done; a held service answers as if it had never started, social with an error
// outside the account contract. The account is held as well. The boot splash stays up until the
// event, then a confirmed session with saved consent starts the shell and reads the friends.

const calls = vi.hoisted(() => [] as number[]);
const handlers = vi.hoisted(() => new Map<string, Array<(event: { data: unknown }) => void>>());
const answers = vi.hoisted(() => new Map<number, unknown>());
const mapping = vi.hoisted(() => ({ on: false, last: -1 }));

vi.mock('@wailsio/runtime', async () => {
  const runtime = (await import('./lib/testing/dom')).wailsRuntime();
  runtime.Events.On = vi.fn((name: string | undefined, cb: (event: unknown) => void) => {
    if (!name) return () => {};
    handlers.set(name, [...(handlers.get(name) ?? []), cb as (event: { data: unknown }) => void]);
    return () => handlers.set(name, (handlers.get(name) ?? []).filter((other) => other !== cb));
  });
  return {
    ...runtime,
    Window: { ...runtime.Window, IsFullscreen: vi.fn(async () => false) },
    Call: {
      ByID: vi.fn((id: number) => {
        if (mapping.on) mapping.last = id;
        else calls.push(id);
        return Promise.resolve(answers.has(id) ? answers.get(id) : null);
      }),
    },
  };
});
vi.mock('./lib/services/backend', () => ({ inWails: true }));

const bindings = import.meta.glob('../bindings/typhon/**/*.ts', { eager: true }) as Record<string, Record<string, unknown>>;

/** Bound method id → `package.Method`: each generated binding is called once with the recorder on. */
function boundMethods(): Map<number, string> {
  const methods = new Map<number, string>();
  mapping.on = true;
  try {
    for (const [path, module] of Object.entries(bindings)) {
      const file = /bindings\/typhon\/(?:internal\/)?(.+)\.ts$/.exec(path)?.[1] ?? path;
      if (/(^|\/)(index|models)$/.test(file)) continue;
      const pkg = file.includes('/') ? file.slice(0, file.lastIndexOf('/')) : file;
      for (const [name, value] of Object.entries(module)) {
        if (typeof value !== 'function') continue;
        mapping.last = -1;
        try {
          void (value as () => Promise<unknown>)().catch(() => {});
        } catch {
          // A binding that checks its arguments before calling Go is not one an init reaches bare.
          continue;
        }
        if (mapping.last >= 0) methods.set(mapping.last, `${pkg}.${name}`);
      }
    }
  } finally {
    mapping.on = false;
  }
  return methods;
}

// `grep -rn 'handoffgate.Startup' internal/`: the bound services whose startup a successor holds back.
// compat's held part is its Sharer, which binds nothing.
const HELD = new Set([
  'account', 'accountsync', 'achievementsync', 'cloudsaves', 'diagnostics', 'discord', 'download', 'extlib', 'gamemode',
  'heartbeat', 'install', 'lan', 'library', 'media', 'metadata', 'online', 'overlay', 'relocate', 'savebackup',
  'social', 'sources', 'titlesdict', 'updates', 'usagestats', 'wrappers',
]);
// Set as the metadata service module loads: a field in memory, no file, no error, needed before
// metadata's own startup runs after the gate.
const AT_IMPORT = new Set(['metadata.SetLanguage']);

const ACTIVE = { active: true, phaseStart: Date.now(), version: '1.5.0', background: '#101418' };
const USER = { id: 'u1', username: 'player', displayName: 'Player', email: 'p@example.test', avatarUrl: '' };

beforeAll(() => {
  Object.defineProperty(Element.prototype, 'animate', {
    value: () => ({
      cancel: () => {},
      finished: Promise.resolve(),
      set onfinish(done: () => void) {
        done();
      },
    }),
    configurable: true,
    writable: true,
  });
});

afterAll(() => {
  settings.set(null);
  Reflect.deleteProperty(Element.prototype, 'animate');
});

function named(ids: number[], methods: Map<number, string>): string[] {
  return ids.map((id) => methods.get(id) ?? `unknown.${id}`);
}

function held(names: string[]): string[] {
  return names.filter((name) => HELD.has(name.split('.')[0]) && !AT_IMPORT.has(name));
}

describe('a successor of a seamless restart, before the old launcher is gone', () => {
  it('holds the account and shell until the previous launcher is gone, then starts the signed-in services', async () => {
    const methods = boundMethods();
    const id = (name: string) => [...methods].find(([, method]) => method === name)?.[0] ?? -1;
    expect(id('selfupdate.HandoffInfo')).toBeGreaterThan(-1);
    expect(id('social.Friends')).toBeGreaterThan(-1);
    answers.set(id('selfupdate.HandoffInfo'), ACTIVE);
    answers.set(id('gamemode.Status'), { blocked: false });
    answers.set(id('account.Bootstrap'), { status: 'authenticated', user: USER, reason: '' });
    // Answers Go never gives as null: one would throw in a store subscriber and stop every store.
    answers.set(id('selfupdate.GetStatus'), { state: 'idle', currentVersion: '1.5.0' });
    answers.set(id('navigationservice.TakePendingLink'), { query: '', invalid: false });

    answers.set(id('legal.Version'), 'test');
    settings.set({ accountSync: true, legalAcceptedVersion: 'test', telemetryConsentVersion: currentTelemetryConsent } as Settings);
    await loadHandoff();
    const view = render(App);
    // Let every answer already asked for land, and what it sets off ask in turn.
    for (let i = 0; i < 20; i++) await tick();

    expect(get(authState)).toBe('bootstrapping');
    expect(document.querySelector('.boot')).not.toBeNull();
    expect(document.querySelector('nav')).toBeNull();
    expect(held(named(calls, methods))).toEqual([]);

    const before = calls.length;
    for (const handler of [...(handlers.get('launcher:handoff_done') ?? [])]) handler({ data: { ...ACTIVE, active: false } });
    await vi.waitFor(() => expect(get(authState)).toBe('authenticated'));
    await vi.waitFor(() => expect(document.querySelector('nav')).not.toBeNull());
    await vi.waitFor(() => expect(named(calls.slice(before), methods)).toContain('social.Kick'));
    expect(named(calls.slice(before), methods).filter((name) => name === 'account.Bootstrap')).toHaveLength(1);
    expect(named(calls.slice(before), methods)).toEqual(expect.arrayContaining(['download.List', 'install.List', 'library.GetGames', 'social.Kick', 'online.Kick']));
    view.unmount();
  }, 60_000);
});

describe('a session rejected while the launcher is open', () => {
  it.each(['menu', 'saves', 'stats'])('drops the old player’s %s and filters before opening the guest library', async (opening) => {
    const methods = boundMethods();
    const id = (name: string) => [...methods].find(([, method]) => method === name)?.[0] ?? -1;
    const emit = (name: string, data: unknown) => {
      for (const handler of [...(handlers.get(name) ?? [])]) handler({ data });
    };
    stubResizeObserver();
    const game = { id: 'game-1', title: 'Previous title', installDir: '/test/game', executable: '' };
    const group = { id: 'group-1', name: 'Previous collection' };
    resetHistory();
    authState.set('bootstrapping');
    currentUser.set(null);
    answers.set(id('selfupdate.HandoffInfo'), { ...ACTIVE, active: false });
    answers.set(id('gamemode.Status'), { blocked: false });
    answers.set(id('account.Bootstrap'), { status: 'authenticated', user: USER, reason: '' });
    answers.set(id('selfupdate.GetStatus'), { state: 'idle', currentVersion: '1.5.0' });
    answers.set(id('navigationservice.TakePendingLink'), { query: '', invalid: false });
    answers.set(id('legal.Version'), 'test');
    answers.set(id('library.GetGames'), [game]);
    answers.set(id('library.GetCollections'), [group]);
    const days = Array.from({ length: 7 }, (_, day) => ({ date: `2026-11-${String(day + 5).padStart(2, '0')}`, seconds: 0 }));
    const week = { period: 'week', from: '2026-11-05', to: '2026-11-11', days, longest: null };
    answers.set(id('playlog.Stats'), {
      ...week, days: days.map((day, i) => ({ ...day, seconds: i === 3 ? 120 : 0 })), totalSeconds: 120, sessions: 1,
      top: [{ gameId: 'deleted', title: 'Previous chart', seconds: 120, sessions: 1 }],
    });
    answers.set(id('playlog.Sessions'), { ...week, sessions: [], count: 0, olderNotKept: false });
    libraryChoices.set({ ...DEFAULT_CHOICES, search: 'Previous', collection: group.id });
    settings.set({ accountSync: true, legalAcceptedVersion: 'test', telemetryConsentVersion: currentTelemetryConsent } as Settings);
    await loadHandoff();
    const view = render(App);
    try {
      await vi.waitFor(() => expect(document.body.textContent).toContain(group.name));
      const search = () => document.querySelector<HTMLInputElement>(`input[placeholder="${msg('games.librarySearchPlaceholder')}"]`);
      expect(search()?.value).toBe('Previous');
      if (opening === 'menu') {
        expect(openGameMenu(game.id, { at: { x: 4, y: 4 }, focus: 'menu', trigger: null, source: null })).toBe(true);
        await vi.waitFor(() => expect(document.querySelector('#game-menu')).not.toBeNull());
      } else if (opening === 'stats') {
        navigate('stats');
        await vi.waitFor(() => expect(document.body.textContent).toContain('Previous chart'));
        expect(document.querySelectorAll('.chart-box [role="radio"]')).toHaveLength(7);
      } else {
        openSaveBackups(game.id);
        await vi.waitFor(() => expect(document.querySelector('[role="dialog"]')?.textContent).toContain(game.title));
      }

      answers.set(id('account.Bootstrap'), { status: 'unauthenticated', reason: '' });
      emit(AppEvents.AccountSessionRejected, null);
      await vi.waitFor(() => expect(get(authState)).toBe('unauthenticated'));
      emit(AppEvents.LibraryUpdated, [{ ...game, title: 'Guest title' }]);
      emit(AppEvents.LibraryCollections, []);
      await enterAsGuest();
      await vi.waitFor(() => expect(document.querySelector('nav')).not.toBeNull());

      expect(document.body.textContent).not.toContain(group.name);
      expect(document.body.textContent).not.toContain(game.title);
      expect(document.querySelector('#game-menu')).toBeNull();
      expect(search()?.value).toBe('');
      if (opening === 'stats') {
        answers.set(id('playlog.Stats'), { ...week, totalSeconds: 0, sessions: 0, top: [] });
        navigate('stats');
        await vi.waitFor(() => expect(document.body.textContent).toContain(msg('stats.empty')));
        expect(document.body.textContent).not.toContain('Previous chart');
        expect(document.querySelector('.chart-box')).toBeNull();
      }
      expect(get(libraryChoices)).toEqual(DEFAULT_CHOICES);
    } finally {
      view.unmount();
      vi.unstubAllGlobals();
      closeSaveBackups();
      closeGameMenu();
      libraryChoices.set(DEFAULT_CHOICES);
    }
  }, 60_000);
});
