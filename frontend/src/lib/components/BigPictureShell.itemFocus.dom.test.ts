import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { CurrentUser } from '../services/account';
import type { Download } from '../services/downloads';
import { accept, emptyFriendsPage, friends, type FriendsPage, type RequestView } from '../services/social';
import { queryCatalogGames, type CatalogPage } from '../services/sources';
import { downloads } from '../stores/downloads';
import type { Settings } from '../services/settings';
import { settings } from '../stores/settings';
import { authState, currentUser } from '../stores/user';
import { user } from '../testing/dom';
import { focusHandOff } from '../utils/focusHandOff';
import BigPictureHarness from '../testing/BigPictureHarness.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/social', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/social')>()),
  friends: vi.fn(),
  accept: vi.fn(),
  decline: vi.fn(),
  refresh: vi.fn(async () => {}),
}));
vi.mock('../services/downloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/downloads')>()),
  cancelDownload: vi.fn(),
  moveDownloadUp: vi.fn(),
}));
vi.mock('../services/sources', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../services/sources')>()),
  queryCatalogGames: vi.fn(),
}));
vi.mock('../bigpicture/components/HomePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/LibraryPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/GamePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/SettingsPage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));
vi.mock('../bigpicture/components/ProfilePage.svelte', async () => ({ default: (await import('../testing/BigPicturePageStub.svelte')).default }));

const services = await import('../services/downloads');

let app: HTMLDivElement;

beforeEach(() => {
  app = document.createElement('div');
  app.id = 'app';
  document.body.append(app);
  // Big Picture navigates only among controls that have a box; jsdom lays nothing out.
  vi.spyOn(Element.prototype, 'getClientRects').mockImplementation(() => [{}] as unknown as DOMRectList);
  settings.set({ accountSync: true, libraryPath: '/games', downloadsPath: '/downloads' } as unknown as Settings);
});

afterEach(() => {
  app.remove();
  downloads.set([]);
  authState.set('bootstrapping');
  currentUser.set(null);
  settings.set(null);
  vi.restoreAllMocks();
  vi.mocked(friends).mockReset();
  vi.mocked(accept).mockReset();
  vi.mocked(services.cancelDownload).mockReset();
  vi.mocked(services.moveDownloadUp).mockReset();
  vi.mocked(queryCatalogGames).mockReset();
});

const focused = () => (document.activeElement as HTMLElement | null)?.dataset?.bpFocus ?? '';

function control(key: string): HTMLElement {
  const found = [...document.querySelectorAll<HTMLElement>('[data-bp-focus]')].find((node) => node.dataset.bpFocus === key);
  expect(found, key).toBeDefined();
  return found!;
}

async function openSection(name: string) {
  render(BigPictureHarness, { target: app });
  const keys = user();
  await screen.findByRole('button', { name: 'Play' });
  await keys.keyboard('{F10}');
  await vi.waitFor(() => expect(focused()).toBe('menu-resume'));
  control(`menu-${name}`).focus();
  await keys.keyboard('{Enter}');
  return keys;
}

// A gamepad's A: the shell presses the control that holds focus.
async function pressA(keys: ReturnType<typeof user>, key: string) {
  await vi.waitFor(() => expect(control(key).matches(':disabled, [aria-busy="true"]')).toBe(false));
  control(key).focus();
  expect(focused()).toBe(key);
  await keys.keyboard('{Enter}');
}

function request(id: string): RequestView {
  return { id, username: id, displayName: id, avatarUrl: '' } as unknown as RequestView;
}

function page(incoming: string[]): FriendsPage {
  return { ...emptyFriendsPage(), incoming: incoming.map(request) };
}

function queued(id: string): Download {
  return {
    id, name: `Game ${id}`, type: 'torrent', source: '', infoHash: `hash-${id}`, destination: `/games/${id}`,
    status: 'queued', progress: 0, downloaded: 0, total: 1000, downloadSpeed: 0, uploadSpeed: 0, etaSeconds: -1,
    seeders: 0, peers: 0, files: [], seeding: false, stalled: false, stalledSince: null,
    addedAt: '2026-09-08T00:00:00Z', completedAt: null, error: '', origin: {},
  } as Download;
}

describe('Big Picture: focus after an action takes the focused item away', () => {
  it('Friends: accepting a request moves focus to the next request\'s Accept, not to Back', async () => {
    currentUser.set({ id: 'me', username: 'me', displayName: 'Me' } as CurrentUser);
    authState.set('authenticated');
    vi.mocked(friends).mockResolvedValueOnce(page(['x', 'y'])).mockResolvedValue(page(['y']));
    vi.mocked(accept).mockResolvedValue(undefined);
    const keys = await openSection('social');
    await pressA(keys, 'social-tab-requests');

    await pressA(keys, 'social-accept-x');

    await vi.waitFor(() => expect(focused()).toBe('social-accept-y'));
    expect(accept).toHaveBeenCalledWith('x');
  });

  it('Friends: accepting the last request moves focus to the one above it', async () => {
    currentUser.set({ id: 'me', username: 'me', displayName: 'Me' } as CurrentUser);
    authState.set('authenticated');
    vi.mocked(friends).mockResolvedValueOnce(page(['x', 'y'])).mockResolvedValue(page(['x']));
    vi.mocked(accept).mockResolvedValue(undefined);
    const keys = await openSection('social');
    await pressA(keys, 'social-tab-requests');

    await pressA(keys, 'social-accept-y');

    await vi.waitFor(() => expect(focused()).toBe('social-accept-x'));
  });

  it('Downloads: cancelling a queued download moves focus to the next one\'s Cancel, then the previous, then the page default', async () => {
    downloads.set([queued('a'), queued('b'), queued('c')]);
    vi.mocked(services.cancelDownload).mockImplementation(async (id: string) => {
      downloads.update((list) => list.filter((item) => item.id !== id));
    });
    const keys = await openSection('downloads');

    await pressA(keys, 'queue:b:cancel');
    await pressA(keys, 'confirm:accept');
    await vi.waitFor(() => expect(focused()).toBe('queue:c:cancel'));

    await pressA(keys, 'queue:c:cancel');
    await pressA(keys, 'confirm:accept');
    await vi.waitFor(() => expect(focused()).toBe('queue:a:cancel'));

    await pressA(keys, 'queue:a:cancel');
    await pressA(keys, 'confirm:accept');
    await vi.waitFor(() => expect(focused()).toBe('transfers:add'));
  });

  it('Downloads: a download moved to the top keeps focus in its own card', async () => {
    downloads.set([queued('a'), queued('b')]);
    vi.mocked(services.moveDownloadUp).mockImplementation(async () => {
      downloads.set([queued('b'), queued('a')]);
    });
    const keys = await openSection('downloads');

    await pressA(keys, 'queue:b:up');

    await vi.waitFor(() => expect(focused()).toBe('queue:b:down'));
  });

  it('respects a dialog handing focus to Start after its library setup disappears', async () => {
    vi.spyOn(document, 'hasFocus').mockReturnValue(true);
    await openSection('downloads');
    const dialog = document.createElement('div');
    dialog.setAttribute('data-bp-scope', '');
    dialog.innerHTML = '<button data-bp-focus="create">Create</button><button data-bp-focus="cancel" data-bp-default>Cancel</button><button data-bp-focus="start">Start</button>';
    control('nav-downloads').parentElement!.append(dialog);
    const create = control('create');
    create.focus();
    const handOff = focusHandOff();
    create.remove();
    await handOff(() => control('start'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(focused()).toBe('start');
  });

  it('returns from the on-screen keyboard to its opener even when another button is the default', async () => {
    vi.spyOn(document, 'hasFocus').mockReturnValue(true);
    vi.mocked(queryCatalogGames).mockResolvedValue({ items: [], total: 0, page: 1, facets: [] } as unknown as CatalogPage);
    const keys = await openSection('catalog');
    await vi.waitFor(() => control('catalog:search'));
    // In download setup the equivalent opener is Type path and the default is Cancel.
    control('catalog:search').removeAttribute('data-bp-default');
    control('catalog:back').setAttribute('data-bp-default', '');
    await pressA(keys, 'catalog:search');
    await vi.waitFor(() => expect(focused()).toMatch(/^key-/));
    await keys.keyboard('{Escape}');
    await vi.waitFor(() => expect(focused()).toBe('catalog:search'));
  });

  it('Catalog: the genre chip that was pressed keeps focus across the reload', async () => {
    const facets = [{ label: 'Action', count: 3 }, { label: 'Puzzle', count: 2 }];
    let answer!: (value: CatalogPage) => void;
    vi.mocked(queryCatalogGames)
      .mockResolvedValueOnce({ items: [], total: 0, page: 1, facets } as unknown as CatalogPage)
      .mockImplementationOnce(() => new Promise((resolve) => { answer = resolve; }));
    const keys = await openSection('catalog');
    await vi.waitFor(() => control('catalog:genre:Puzzle'));

    await pressA(keys, 'catalog:genre:Puzzle');
    await vi.waitFor(() => expect(queryCatalogGames).toHaveBeenCalledTimes(2));
    expect(focused()).toBe('catalog:genre:Puzzle');

    answer({ items: [], total: 0, page: 1, facets } as unknown as CatalogPage);
    await vi.waitFor(() => expect(control('catalog:genre:Puzzle').classList.contains('selected')).toBe(true));
    expect(focused()).toBe('catalog:genre:Puzzle');
  });
});
