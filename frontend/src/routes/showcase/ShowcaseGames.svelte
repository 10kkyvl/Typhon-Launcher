<script lang="ts">
  import { BellOff } from '@lucide/svelte';
  import Artwork from '../../lib/components/Artwork.svelte';
  import GameLink from '../../lib/components/GameLink.svelte';
  import GameListRow from '../../lib/components/GameListRow.svelte';
  import GameSavesBackups from '../../lib/components/GameSavesBackups.svelte';
  import GameSavesCloud from '../../lib/components/GameSavesCloud.svelte';
  import GameSavesFolder from '../../lib/components/GameSavesFolder.svelte';
  import HeroCarousel, { type HeroSlide } from '../../lib/components/HeroCarousel.svelte';
  import SaveConflictNotice from '../../lib/components/SaveConflictNotice.svelte';
  import StatusBadge from '../../lib/components/StatusBadge.svelte';
  import type { SavesResult } from '../../lib/services/library';
  import type { Snapshot } from '../../lib/services/savebackup';
  import { libraryGames } from '../../lib/stores/library';
  import { toast } from '../../lib/stores/toasts';
  import ShowcaseRow from './ShowcaseRow.svelte';
  import ShowcaseSection from './ShowcaseSection.svelte';
  import { menuButtonHandlers, type MenuTriggerProps } from '../../lib/components/menu';

  const LAUNCH_MS = 2000;

  // A game link opens a real page: the first game of the library, when there is one.
  const linked = $derived($libraryGames[0] ?? null);

  // One sample game whose Play launches for two seconds, then runs until Stop: in the row and the carousel.
  let running = $state(false);
  let launching = $state(false);

  const said = (what: string) => (id: string) => toast(`${what}: ${id}`, 'info');

  // A row's "…" as the library draws it, a menu button; here it says it was pressed instead of opening a menu.
  function moreMenu(id: string, title: string, key: string): MenuTriggerProps & { label: string } {
    return {
      id: `showcase-more-${key}`,
      'aria-haspopup': 'menu',
      'aria-expanded': false,
      'aria-controls': undefined,
      ...menuButtonHandlers({ open: () => false, show: () => said('More')(id), close: () => {} }),
      label: `Actions for ${title}`,
    };
  }

  // A row's own action that runs for two seconds, as Unwatch waits on Go.
  let unwatching = $state(false);
  function unwatch() {
    if (unwatching) return;
    unwatching = true;
    setTimeout(() => (unwatching = false), LAUNCH_MS);
  }

  function launch() {
    launching = true;
    setTimeout(() => {
      launching = false;
      running = true;
    }, LAUNCH_MS);
  }

  // The saves view's cloud copy whose Sync now runs for two seconds.
  let syncing = $state(false);
  function sync() {
    if (syncing) return;
    syncing = true;
    setTimeout(() => (syncing = false), LAUNCH_MS);
  }

  const pressed = (what: string) => () => toast(`${what} pressed`, 'info');
  const cloudActions = {
    onsettings: pressed('Open settings'),
    onsync: pressed('Sync now'),
    onresolve: pressed('Resolve'),
    onpull: pressed('Pull'),
    ondelete: pressed('Delete remote'),
  };
  const syncedAt = '2026-11-01T10:00:00Z';

  // The saves view's folder and backups. "Back up now" in the first list runs for two seconds.
  const folderActions = { onopen: pressed('Open'), onchange: pressed('Change'), onpick: pressed('Choose folder'), onsource: pressed('PCGamingWiki') };
  const folder: SavesResult = {
    path: 'C:/Users/me/Saved Games/Hades',
    candidates: null,
    unreadable: 0,
    hint: { source: 'PCGamingWiki', license: 'CC BY-NC-SA 3.0', via: 'Ludusavi', pageUrl: '' },
  };
  const candidates: SavesResult = { path: '', candidates: ['C:/Users/me/Documents/Hades', 'D:/Games/Hades/Saves'], unreadable: 0, hint: null };
  const notFound: SavesResult = { path: '', candidates: null, unreadable: 1, hintsError: 'unreachable', hint: null };
  const backup = (id: string, patch: Partial<Snapshot> = {}): Snapshot => ({
    id,
    gameId: 'sample-hades',
    kind: 'manual',
    createdAt: '2026-11-01T10:00:00Z',
    sourcePath: '',
    sizeBytes: 2_400_000,
    files: 12,
    digest: '',
    ...patch,
  });
  const backups: Snapshot[] = [
    backup('manual'),
    backup('session', { kind: 'session', createdAt: '2026-10-28T21:15:00Z', playedAfterKnown: true, playedAfterSeconds: 5400 }),
    backup('large', { kind: 'update', createdAt: '2026-10-20T09:00:00Z', sizeBytes: 3_200_000_000, files: 840, large: true }),
    backup('broken', { createdAt: '2026-10-01T12:00:00Z', broken: true, problem: 'The archive ends early' }),
  ];
  let creating = $state(false);
  function create() {
    if (creating) return;
    creating = true;
    setTimeout(() => (creating = false), LAUNCH_MS);
  }
  const backupActions = { onrestore: (s: Snapshot) => toast(`Restore pressed: ${s.id}`, 'info'), ondelete: (s: Snapshot) => toast(`Delete pressed: ${s.id}`, 'info') };
  const conflict = { localUpdatedAt: '2026-11-01T10:00:00Z', remoteUpdatedAt: '2026-11-02T18:30:00Z', remoteDevice: 'Steam Deck' };

  // The samples claim no stage: a game with wide art shows its words alone, one without shows its
  // cover (the app's own picture), its generated art when it has none or both covers fail to load.
  const slides = $derived<HeroSlide[]>([
    { id: 'sample-celeste', title: 'Celeste', art: {}, line: 'No cover: its generated art. Press Play: it launches for two seconds, then runs', running, launching },
    { id: 'sample-staged', title: 'A game on the stage', staged: true, art: {}, line: 'Wide art: the stage draws it, the block holds only the words' },
    { id: 'sample-poster', title: 'A game with no wide art', art: { cover: '/typhon.png' }, line: 'Its cover in the block · 42 h' },
    { id: 'sample-broken', title: 'Hollow Knight', art: { cover: '/missing-cover.png', fallback: '/missing-own.png' }, line: 'Both covers fail: the generated art' },
  ]);
</script>

<ShowcaseSection title="Games" note="The parts a game is shown with: the hero carousel, the list row, its saves (folder, backups, cloud copy) and its save conflict banner. Data and callbacks come from the page.">
  <ShowcaseRow caption="Hero carousel: four slides (no art, on the stage, a cover, covers that fail); moves every 7 s unless held" stack>
    <HeroCarousel level={4} {slides} onopen={said('Open')} onplay={launch} onstop={() => (running = false)} />
  </ShowcaseRow>

  <ShowcaseRow caption="Hero carousel: one slide, running; one slide, launching" stack>
    <HeroCarousel level={4} slides={[{ id: 'sample-outer-wilds', title: 'Outer Wilds', staged: true, art: {}, line: 'Playing now', running: true }]} onopen={said('Open')} onplay={said('Play')} onstop={said('Stop')} />
    <HeroCarousel level={4} slides={[{ id: 'sample-hades', title: 'Hades', art: {}, line: 'Starting…', launching: true }]} onopen={said('Open')} onplay={said('Play')} onstop={said('Stop')} />
  </ShowcaseRow>

  <ShowcaseRow caption="Game links: a title, a long title cut on one line, a cover beside its title (pointer only), a game with no page (plain text); they open the library's first game">
    <GameLink id={linked?.id} name={linked?.title ?? 'The library is empty'} />
    <span class="cut"><GameLink id={linked?.id} name="Disco Elysium – The Final Cut, a title long enough to be cut" truncate /></span>
    <span class="linked">
      <span class="thumb">
        <GameLink id={linked?.id} name={linked?.title ?? 'Hades'} repeat>
          <Artwork src="" alt="" label={linked?.title ?? 'Hades'} seed={linked?.id ?? 'sample-hades'} ratio="3 / 4" radius="var(--radius-xs)" />
        </GameLink>
      </span>
      <GameLink id={linked?.id} name={linked?.title ?? 'Hades'} />
    </span>
    <GameLink id="" name="Hades (no page)" />
  </ShowcaseRow>

  <ShowcaseRow caption="List rows: idle with marks, one that launches when pressed, running, launching, favourite with no art" stack>
    <ul class="list">
      <GameListRow id="sample-hades" title="Hades" details={['Played yesterday', '42 h']} size="14.2 GB" onopen={said('Open')} onplay={said('Play')} onstop={said('Stop')} menu={moreMenu('sample-hades', 'Hades', 'hades')}>
        {#snippet marks()}<StatusBadge kind="neutral" label="Steam" dot={false} />{/snippet}
      </GameListRow>
      <GameListRow id="sample-celeste" title="Celeste" details={['Press Play: it launches for two seconds, then runs']} size="1.2 GB" {running} {launching} onopen={said('Open')} onplay={launch} onstop={() => (running = false)} menu={moreMenu('sample-celeste', 'Celeste', 'celeste')} />
      <GameListRow id="sample-outer-wilds" title="Outer Wilds" details={['Playing now']} running onopen={said('Open')} onplay={said('Play')} onstop={said('Stop')} menu={moreMenu('sample-outer-wilds', 'Outer Wilds', 'outer-wilds')} />
      <GameListRow id="sample-tunic" title="Tunic" details={['Starting…']} size="2.8 GB" launching onopen={said('Open')} onplay={said('Play')} onstop={said('Stop')} menu={moreMenu('sample-tunic', 'Tunic', 'tunic')} />
      <GameListRow id="sample-disco" title="Disco Elysium – The Final Cut, a title long enough to be cut" details={['Never played']} size="21 GB" favorite onopen={said('Open')} menu={moreMenu('sample-disco', 'Disco Elysium', 'disco')} />
    </ul>
  </ShowcaseRow>

  <ShowcaseRow caption="List rows as the library draws them: plain titles, the backdrop follows the row, a watched game with Unwatch (busy for two seconds when pressed)" stack>
    <ul class="list">
      <GameListRow id="sample-hades" title="Hades" details={['Played yesterday', '42 h']} size="14.2 GB" titleTone="plain" ambient onopen={said('Open')} onplay={said('Play')} onstop={said('Stop')} menu={moreMenu('sample-hades', 'Hades', 'hades-library')} />
      <GameListRow
        id="sample-silksong"
        title="Hollow Knight: Silksong"
        details={['Watched']}
        titleTone="plain"
        ambient
        actions={[{ id: 'unwatch', label: 'Unwatch', icon: BellOff, busy: unwatching, onclick: unwatch }]}
        onopen={said('Open')}
      />
    </ul>
  </ShowcaseRow>

  <ShowcaseRow caption="Saves view, the cloud copy: off, signed out, unknown to the catalog, no copy yet, synced (Sync now runs for two seconds), held back while the game runs" stack>
    <div class="part"><GameSavesCloud availability="off" {...cloudActions} /></div>
    <div class="part"><GameSavesCloud availability="signed-out" {...cloudActions} /></div>
    <div class="part"><GameSavesCloud availability="no-catalog" {...cloudActions} /></div>
    <div class="part"><GameSavesCloud availability="on" {...cloudActions} /></div>
    <div class="part"><GameSavesCloud availability="on" game={{ state: 'synced', code: '', syncedAt }} busy={syncing} {...cloudActions} onsync={sync} /></div>
    <div class="part"><GameSavesCloud availability="on" game={{ state: 'synced', code: '', syncedAt }} running {...cloudActions} /></div>
  </ShowcaseRow>

  <ShowcaseRow caption="Saves view, the cloud copy: in conflict, failed with its code's text, left out by the player" stack>
    <div class="part"><GameSavesCloud availability="on" game={{ state: 'conflict', code: '', syncedAt }} {...cloudActions} /></div>
    <div class="part"><GameSavesCloud availability="on" game={{ state: 'failed', code: 'cloud.network', syncedAt }} {...cloudActions} /></div>
    <div class="part"><GameSavesCloud availability="on" game={{ state: 'skipped', code: 'cloud.excluded', syncedAt: '' }} {...cloudActions} /></div>
  </ShowcaseRow>

  <ShowcaseRow caption="Saves view, the folder: looking for it, found with where the hint came from, several candidates, not found (part unreadable, hints failed)" stack>
    <div class="part"><GameSavesFolder saves={null} loading title="Hades" {...folderActions} /></div>
    <div class="part"><GameSavesFolder saves={folder} title="Hades" {...folderActions} /></div>
    <div class="part"><GameSavesFolder saves={candidates} title="Hades" {...folderActions} /></div>
    <div class="part"><GameSavesFolder saves={notFound} title="Hades" {...folderActions} /></div>
  </ShowcaseRow>

  <ShowcaseRow caption="Saves view, the backups: a list with a session, a large and a damaged backup (Back up now runs for two seconds); the game running; no backups yet; loading" stack>
    <div class="part"><GameSavesBackups snapshots={backups} busy={creating} {creating} canCreate oncreate={create} {...backupActions} /></div>
    <div class="part"><GameSavesBackups snapshots={backups.slice(0, 1)} running canCreate oncreate={pressed('Back up now')} {...backupActions} /></div>
    <div class="part"><GameSavesBackups snapshots={[]} canCreate oncreate={pressed('Back up now')} {...backupActions} /></div>
    <div class="part"><GameSavesBackups snapshots={[]} loading oncreate={pressed('Back up now')} {...backupActions} /></div>
  </ShowcaseRow>

  <ShowcaseRow caption="Save conflict banner of the game page: both dates and the cloud copy's device, without a device, before the details load" stack>
    <SaveConflictNotice {conflict} onresolve={pressed('Resolve conflict')} />
    <SaveConflictNotice conflict={{ ...conflict, remoteDevice: '' }} onresolve={pressed('Resolve conflict')} />
    <SaveConflictNotice onresolve={pressed('Resolve conflict')} />
  </ShowcaseRow>
</ShowcaseSection>

<style>
  .cut {
    display: flex;
    max-width: 20rem;
  }

  .linked {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .thumb {
    width: 4.8rem;
    border-radius: var(--radius-xs);
  }

  .part {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    max-width: 64rem;
  }

  .list {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    max-width: 96rem;
    margin: 0;
    padding: 0;
    list-style: none;
  }
</style>
