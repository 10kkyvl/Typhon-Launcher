<script lang="ts">
  import ContextMenu from './ContextMenu.svelte';
  import GameStatusModal from './GameStatusModal.svelte';
  import GameTagsModal from './GameTagsModal.svelte';
  import RemoveGameModal from './RemoveGameModal.svelte';
  import SavesCandidatesModal from './SavesCandidatesModal.svelte';
  import ConfirmModal from './ConfirmModal.svelte';
  import { quickActions, steamEligible, type QuickAction } from '../game/quickActions';
  import { addToSteamPrompt } from '../confirm/prompts';
  import {
    addToSteam,
    createShortcut,
    locateSaves,
    playGame,
    playGameProfile,
    removeFromSteam,
    removeShortcut,
    setFavorite,
    setHidden,
    setSavesDir,
    steamStatus,
    stopGame,
    type LibraryGame,
    type SavesResult,
  } from '../services/library';
  import { openGameFolder, openFolder } from '../services/settings';
  import { profileIdFromItem, withProfileItems } from '../game/profiles';
  import { openMoveGame } from '../game/actions/move';
  import { chooseSavesDir } from '../game/actions/saves';
  import { fileWriteHeld, fileWrites } from '../game/fileWrites.svelte';
  import { share as shareLan, shares, unshare as unshareLan } from '../stores/lan';
  import { settings } from '../stores/settings';
  import { closeGameMenu, GAME_MENU_ID, gameMenu, type GameMenuState } from '../stores/gameMenu';
  import { libraryGamesById, runningGames } from '../stores/library';
  import { navigate } from '../stores/router';
  import { openGameProperties } from '../stores/gameProperties';
  import { openRedist } from '../stores/redist';
  import { openSaveBackups, saveBackupsEnabled } from '../stores/savebackup';
  import { get } from 'svelte/store';
  import { toast } from '../stores/toasts';
  import { userSession } from '../stores/user';
  import { verify } from '../stores/updates';
  import { actionErrorText, lateErrorText, lateGameErrorText } from '../library/errors';
  import { lateMarkError } from '../game/markMessages';
  import { isEmulated } from '../library/emulation';
  import { externalLabel, isExternal, isLaunchable } from '../library/external';
  import { msg } from '../i18n';
  import { canTakeFocus, focusQuietly, initialFocus } from '../layers/focus';
  import { topModalLayer } from '../layers';
  import { onDestroy, tick } from 'svelte';

  const game = $derived($gameMenu ? ($libraryGamesById.get($gameMenu.gameId) ?? null) : null);

  let steam = $state<{ id: string; added: boolean } | null>(null);
  let steamConfirmID = $state<string | null>(null);
  // The menu closes before its pick runs, so focus is back on the game and a dialog the pick opens
  // returns it there. When the game is gone by then (removed), focus goes to the next game in the same
  // list, else to the page heading. Picked while the page is live: once a dialog is open the page is
  // inert and has nothing to focus.
  let homes: HTMLElement[] = [];
  const returnHome = () => homes.find((home) => home.isConnected && canTakeFocus(home)) ?? null;

  function homesOf(source: HTMLElement | null): HTMLElement[] {
    if (!source) return [];
    let item = source;
    while (item.parentElement && item.parentElement.children.length === 1) item = item.parentElement;
    const neighbour = item.nextElementSibling ?? item.previousElementSibling;
    const heading = source.closest('main')?.querySelector<HTMLElement>('h1') ?? document.querySelector<HTMLElement>('h1');
    return [neighbour instanceof HTMLElement ? initialFocus(neighbour) : null, heading].filter(
      (home): home is HTMLElement => home !== null,
    );
  }

  // The menu's getters are bound to one opening: the store is cleared by the time the menu asks them.
  function triggerOf(menu: GameMenuState): (() => HTMLElement | null) | undefined {
    const id = menu.trigger;
    return id ? () => document.getElementById(id) : undefined;
  }

  // Where focus goes when the menu closes and what had focus before it is gone: the control it was
  // opened next to, or for a pointer open (no control of its own) the game's first control; when the
  // game is gone, the same fallbacks as after a dialog, picked as the menu opens, while the game is there.
  function homeOf(menu: GameMenuState): () => HTMLElement | null {
    const { at, source } = menu;
    const fallbacks = homesOf(source);
    return () => {
      const anchor = 'anchor' in at ? (typeof at.anchor === 'function' ? at.anchor() : at.anchor) : null;
      const home = anchor ?? source;
      return [home ? initialFocus(home) : null, ...fallbacks].find((el) => el?.isConnected && canTakeFocus(el)) ?? null;
    };
  }

  // A game that leaves the library (a background reload) takes its open menu with it.
  $effect(() => {
    if ($gameMenu && !game) closeGameMenu();
  });

  // A pick that changes the game (a mark, its status or tags, hiding, removal) can take it out of the
  // list it was shown in once the library update lands, before or after the call answers. Until focus
  // moves on, a control that leaves with the game hands focus to the homes of that pick instead of
  // dropping it to <body>; one that stays keeps it. Nothing focused at the pick: nothing to follow.
  let unfollow: (() => void) | null = null;

  function followHome() {
    unfollow?.();
    const held = document.activeElement;
    if (!(held instanceof HTMLElement) || held === document.body) return;
    let following = true;
    const stop = () => {
      following = false;
      unsubscribe();
      if (unfollow === stop) unfollow = null;
    };
    const check = () => {
      if (!following) return;
      const active = document.activeElement;
      if (held.isConnected) {
        // A dialog of the pick holds focus meanwhile and gives it back here when it closes.
        if (active !== held && !topModalLayer()) stop();
        return;
      }
      stop();
      if (active && active !== document.body && active.isConnected) return;
      const home = returnHome();
      if (home) focusQuietly(home);
    };
    const unsubscribe = libraryGamesById.subscribe(() => void tick().then(check));
    unfollow = stop;
  }

  onDestroy(() => unfollow?.());

  $effect(() => {
    const menu = $gameMenu;
    steam = null;
    if (!menu) return;
    unfollow?.();
    const id = menu.gameId;
    const current = get(libraryGamesById).get(id);
    if (
      !current ||
      !steamEligible({
        installed: !current.uninstalled,
        hasExecutable: Boolean(current.executable),
        fromSteam: current.external?.provider === 'steam',
      })
    ) {
      return;
    }
    let stale = false;
    steamStatus(id).then(
      (status) => {
        if (!stale && status.supported && status.installed) steam = { id, added: status.added };
      },
      () => {
        // The menu opens often; a failed probe only hides the item instead of nagging on every open.
      },
    );
    return () => {
      stale = true;
    };
  });

  const items = $derived(
    game
      ? withProfileItems(quickActions({
          installed: !game.uninstalled,
          running: $runningGames.has(game.id),
          hasExecutable: Boolean(game.executable),
          launchable: isLaunchable(game),
          external: isExternal(game),
          emulated: isEmulated(game),
          hasShortcut: Boolean(game.shortcutPath),
          lanEnabled: Boolean($settings?.lanSharing),
          lanShared: $shares.some((s) => s.gameId === game.id),
          favorite: Boolean(game.favorite),
          status: game.status ?? '',
          hidden: Boolean(game.hidden),
          saveBackups: $saveBackupsEnabled,
          fromSteam: game.external?.provider === 'steam',
          steam: steam && steam.id === game.id ? { added: steam.added } : null,
        }), game)
      : [],
  );

  let removeOpen = $state(false);
  let removeMode = $state<'disk' | 'library'>('disk');
  let target = $state<LibraryGame | null>(null);

  let savesOpen = $state(false);
  let savesCandidates = $state<string[]>([]);

  let statusOpen = $state(false);
  let statusID = $state<string | null>(null);
  const statusGame = $derived(statusID ? ($libraryGamesById.get(statusID) ?? null) : null);

  let tagsOpen = $state(false);
  let tagsID = $state<string | null>(null);
  const tagsGame = $derived(tagsID ? ($libraryGamesById.get(tagsID) ?? null) : null);

  const CHANGES_GAME: ReadonlySet<QuickAction> = new Set(['favorite-add', 'favorite-remove', 'status', 'tags', 'hide', 'unhide', 'uninstall', 'remove']);

  function run(current: LibraryGame, action: QuickAction, source: HTMLElement | null) {
    homes = homesOf(source);
    if (CHANGES_GAME.has(action)) followHome();
    switch (action) {
      case 'play':
        return guard(() => playGame(current.id), (err) => lateErrorText(err, msg('games.errorPlayFailedFor', { title: current.title })));
      case 'stop':
        return guard(() => stopGame(current.id), (err) => lateErrorText(err, msg('games.errorStopFailedFor', { title: current.title })));
      case 'favorite-add':
        return guard(() => setFavorite(current.id, true), (err) => lateMarkError(err, msg('games.favoriteAddFailedFor', { title: current.title })));
      case 'favorite-remove':
        return guard(() => setFavorite(current.id, false), (err) => lateMarkError(err, msg('games.favoriteRemoveFailedFor', { title: current.title })));
      case 'status':
        statusID = current.id;
        statusOpen = true;
        return;
      case 'tags':
        tagsID = current.id;
        tagsOpen = true;
        return;
      case 'hide':
      case 'unhide':
        return toggleHidden(current, action === 'hide');
      case 'folder':
        return guard(
          () => openGameFolder(current.installDir, current.executable),
          (err) => lateErrorText(err, msg('library.menuFolderFailedFor', { title: current.title })),
        );
      case 'saves':
        return openSaves(current);
      case 'saves-backups':
        openSaveBackups(current.id);
        return;
      case 'verify':
        navigate('game', { id: current.id });
        return verify(current.id);
      case 'redist':
        openRedist(current.id);
        return;
      case 'move':
        openMoveGame(current.id);
        return;
      case 'properties':
        openGameProperties(current.id);
        return;
      case 'lan-share':
        shareLan(current.id);
        return;
      case 'lan-unshare':
        // The LAN store reports its own failures.
        return unshareLan(current.id);
      case 'shortcut-create':
        return guard(() => createShortcut(current.id), (err) => lateErrorText(err, msg('games.shortcutCreateFailedFor', { title: current.title })));
      case 'shortcut-remove':
        return guard(() => removeShortcut(current.id), (err) => lateErrorText(err, msg('games.shortcutRemoveFailedFor', { title: current.title })));
      case 'steam-add':
        steamConfirmID = current.id;
        return;
      case 'steam-remove':
        return steamAction(
          () => removeFromSteam(current.id),
          msg('games.steamRemoved'),
          (err) => lateErrorText(err, msg('games.steamRemoveFailedFor', { title: current.title })),
        );
      case 'uninstall':
      case 'remove':
        target = current;
        removeMode = action === 'uninstall' ? 'disk' : 'library';
        removeOpen = true;
        return;
    }
  }

  // An action fails after the menu that asked for it has closed: its words name the game, then the reason.
  async function guard(action: () => Promise<unknown>, failed: (err: unknown) => string) {
    const started = get(userSession);
    try {
      await action();
    } catch (err) {
      if (started === get(userSession)) toast(failed(err), 'danger');
    }
  }

  async function steamAction(fn: () => Promise<unknown>, done: string, failed: (err: unknown) => string) {
    try {
      await fn();
      toast(done, 'success');
    } catch (err) {
      toast(failed(err), 'danger');
    }
  }

  async function confirmSteamAdd() {
    const id = steamConfirmID;
    if (!id) return;
    await steamAction(
      () => addToSteam(id),
      msg('games.steamAdded'),
      (err) => lateGameErrorText(err, $libraryGamesById.get(id)?.title, 'games.steamAddFailedFor', 'games.steamFailed'),
    );
  }

  async function toggleHidden(current: LibraryGame, on: boolean) {
    try {
      await setHidden(current.id, on);
    } catch (err) {
      toast(lateErrorText(err, msg('games.hideFailedFor', { title: current.title })), 'danger');
    }
  }

  async function openSaves(current: LibraryGame) {
    const started = get(userSession);
    let found: SavesResult;
    try {
      found = await locateSaves(current.id);
    } catch (err) {
      if (started === get(userSession)) toast(lateErrorText(err, msg('library.menuSavesFailedFor', { title: current.title })), 'danger');
      return;
    }
    if (started !== get(userSession)) return;
    const { path, candidates, unreadable } = found;
    if (path) {
      await guard(() => openFolder(path), (err) => lateErrorText(err, msg('library.menuSavesFailedFor', { title: current.title })));
      return;
    }
    if (candidates && candidates.length > 0) {
      target = current;
      savesCandidates = candidates;
      savesOpen = true;
      return;
    }
    toast(
      unreadable > 0
        ? msg('ui.savesPartialUnreadable')
        : msg('ui.savesNotFound'),
    );
    await pickSaves(current);
  }

  // Setting the saves folder is one of the game's file writes (lib/game/fileWrites); opening it is not.
  // While another surface writes that game's files, a pick or a candidate is refused and the toast
  // says which write it waits for.
  const byMenu = {};

  async function writingSaves(current: LibraryGame, run: () => Promise<void>) {
    const end = fileWrites.start(current.id, { kind: 'saves', how: 'browse' }, byMenu);
    if (!end) {
      const running = fileWrites.of(current.id);
      if (running) toast(msg(fileWriteHeld[running.kind]));
      return;
    }
    try {
      await guard(run, (err) => lateErrorText(err, msg('library.menuSavesFailedFor', { title: current.title })));
    } finally {
      end();
    }
  }

  async function pickSaves(current: LibraryGame) {
    await writingSaves(current, async () => {
      const dir = await chooseSavesDir(current.id, current.title);
      if (dir) await openFolder(dir);
    });
  }

  async function useCandidate(dir: string) {
    if (!target) return;
    const current = target;
    savesOpen = false;
    await writingSaves(current, async () => {
      const started = get(userSession);
      await setSavesDir(current.id, dir);
      if (started === get(userSession)) await openFolder(dir);
    });
  }

  // Bound to the game and the opening while the menu is shown: the menu closes, and the store with it,
  // before the pick runs.
  function selectFor(current: LibraryGame, menu: GameMenuState) {
    return (id: string) => {
      const profileID = profileIdFromItem(id);
      if (profileID !== null) {
        void guard(
          () => playGameProfile(current.id, profileID),
          (err) => lateErrorText(err, msg('games.errorPlayFailedFor', { title: current.title })),
        );
        return;
      }
      void run(current, id as QuickAction, menu.source);
    };
  }
</script>

{#if $gameMenu && game && items.length > 0}
  {@const menu = $gameMenu}
  {#key menu}
    <ContextMenu
      {items}
      id={GAME_MENU_ID}
      label={msg('games.installedMenuFor', { title: game.title })}
      at={menu.at}
      initial={menu.focus}
      trigger={triggerOf(menu)}
      returnFocus={homeOf(menu)}
      source={menu.source}
      onselect={selectFor(game, menu)}
      onclose={closeGameMenu}
    />
  {/key}
{/if}

{#if steamConfirmID}
  <ConfirmModal prompt={addToSteamPrompt()} onconfirm={confirmSteamAdd} onclose={() => (steamConfirmID = null)}
    returnFocus={returnHome} errorText={(err) => actionErrorText(err, msg('games.steamFailed'))} />
{/if}

{#if statusGame && statusOpen}
  <GameStatusModal bind:open={statusOpen} game={statusGame} returnFocus={returnHome} />
{/if}

{#if tagsGame && tagsOpen}
  <GameTagsModal bind:open={tagsOpen} game={tagsGame} returnFocus={returnHome} />
{/if}

{#if target}
  <RemoveGameModal bind:open={removeOpen} bind:mode={removeMode} gameId={target.id} title={target.title} external={externalLabel(target)} emulated={isEmulated(target)} returnFocus={returnHome} />

  <SavesCandidatesModal
    bind:open={savesOpen}
    title={target.title}
    candidates={savesCandidates}
    onpick={useCandidate}
    returnFocus={returnHome}
    onbrowse={() => {
      const current = target;
      savesOpen = false;
      if (current) void pickSaves(current);
    }}
  />
{/if}
