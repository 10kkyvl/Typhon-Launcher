<script lang="ts">
  import { onDestroy } from 'svelte';
  import { get } from 'svelte/store';
  import { initNativeLanguage } from './lib/services/system';
  import AppShell from './lib/components/AppShell.svelte';
  import BigPictureShell from './lib/components/BigPictureShell.svelte';
  import { bigPictureActive } from './lib/bigpicture/mode';
  import MoveGameModal from './lib/components/MoveGameModal.svelte';
  import ReleaseNotesModal from './lib/components/ReleaseNotesModal.svelte';
  import GamePropertiesModal from './lib/components/GamePropertiesModal.svelte';
  import SaveBackupsModal from './lib/components/SaveBackupsModal.svelte';
  import GameCrashModal from './lib/components/GameCrashModal.svelte';
  import RedistModal from './lib/components/RedistModal.svelte';
  import CloudConflictModal from './lib/components/CloudConflictModal.svelte';
  import EmulatorNeededModal from './lib/components/EmulatorNeededModal.svelte';
  import BiosNeededModal from './lib/components/BiosNeededModal.svelte';
  import EmulatorBusyModal from './lib/components/EmulatorBusyModal.svelte';
  import LegalAcceptanceScreen from './lib/components/LegalAcceptanceScreen.svelte';
  import TelemetryConsentScreen from './lib/components/TelemetryConsentScreen.svelte';
  import TitleBar from './lib/components/TitleBar.svelte';
  import UpdateOverlay from './lib/components/UpdateOverlay.svelte';
  import UpdateShow from './lib/components/UpdateShow.svelte';
  import { afterHandoff, setShellReady, startStore } from './lib/stores/handoff';
  import { updateShow } from './lib/stores/updateShow';
  import { initDegradedNotices } from './lib/stores/degraded';
  import { initGameModeNotices } from './lib/stores/gamemode';
  import { initMissingImages } from './lib/stores/missingImages';
  import { initPendingLaunch, setWindowReady } from './lib/stores/pendingLaunch';
  import { initDiscovery } from './lib/stores/discovery';
  import { initDownloads } from './lib/stores/downloads';
  import { initPlayThrottle } from './lib/stores/playThrottle';
  import { initAchievements } from './lib/stores/achievements';
  import { initCompletionHints } from './lib/stores/completionHints';
  import { initHistory } from './lib/stores/history';
  import { initWatchlist } from './lib/stores/watchlist';
  import { initScreenshots } from './lib/stores/screenshots';
  import { initLaunchNavigation, setLinksReady } from './lib/stores/launchNavigation';
  import { initInstalls } from './lib/stores/install';
  import { initLan } from './lib/stores/lan';
  import { initNetwork } from './lib/stores/network';
  import { codeText, locale } from './lib/i18n';
  import { confirmLeave, leaveRequest, route, stayHere } from './lib/stores/router';
  import ConfirmModal from './lib/components/ConfirmModal.svelte';
  import { initCollections } from './lib/stores/collections';
  import { initLibrary } from './lib/stores/library';
  import { DEFAULT_CHOICES, libraryChoices } from './lib/stores/libraryPrefs';
  import { closeGameMenu } from './lib/stores/gameMenu';
  import { closeGameProperties } from './lib/stores/gameProperties';
  import { closeRedist } from './lib/stores/redist';
  import { resetCrashes } from './lib/stores/crash';
  import { initMetadata } from './lib/stores/metadata';
  import { initMessaging } from './lib/stores/messaging';
  import { closeMoveGame, initMoves } from './lib/stores/relocate';
  import { initPresence } from './lib/stores/presence';
  import { closeSaveBackups, initSaveBackups } from './lib/stores/savebackup';
  import { initCloudSaves } from './lib/stores/cloudsaves';
  import { initSelfUpdate } from './lib/stores/selfupdate';
  import { initSocial } from './lib/stores/social';
  import { initSources } from './lib/stores/sources';
  import { initSourceProgress } from './lib/stores/sourceProgress';
  import { initSupport } from './lib/stores/support';
  import { initProfileAccentSync } from './lib/stores/profileAccent';
  import { initLegalAcceptance, showLegalAcceptance } from './lib/stores/legalAcceptance';
  import { showTelemetryConsent } from './lib/stores/telemetryConsent';
  import { initUpdates } from './lib/stores/updates';
  import { initWindowState } from './lib/stores/window';
  import { authState, bootSplash, initAuth, userSession } from './lib/stores/user';
  import { refreshStorage, refreshStorageOnFolderChange } from './lib/stores/storage';
  import Activity from './routes/activity/Activity.svelte';
  import AuthScreen from './routes/auth/AuthScreen.svelte';
  import Catalog from './routes/catalog/Catalog.svelte';
  import DiskUsage from './routes/diskusage/DiskUsage.svelte';
  import Downloads from './routes/downloads/Downloads.svelte';
  import GameDetails from './routes/game/GameDetails.svelte';
  import Friends from './routes/friends/Friends.svelte';
  import History from './routes/history/History.svelte';
  import Stats from './routes/stats/Stats.svelte';
  import Installed from './routes/installed/Installed.svelte';
  import Lan from './routes/lan/Lan.svelte';
  import Library from './routes/library/Library.svelte';
  import Profile from './routes/profile/Profile.svelte';
  import Settings from './routes/settings/Settings.svelte';
  import Sources from './routes/sources/Sources.svelte';
  import Support from './routes/support/Support.svelte';
  import UserProfile from './routes/user/UserProfile.svelte';
  import { SHOWCASE, loadShowcase } from './lib/navigation/showcase';

  // afterHandoff: the store reads a service a successor of a seamless restart holds back (handoff.ts).
  onDestroy(initNativeLanguage());
  onDestroy(initWindowState());
  onDestroy(initDegradedNotices());
  onDestroy(afterHandoff(initGameModeNotices));
  onDestroy(afterHandoff(initDownloads));
  onDestroy(afterHandoff(initPlayThrottle));
  onDestroy(initAchievements());
  onDestroy(initCompletionHints());
  onDestroy(afterHandoff(initNetwork));
  onDestroy(afterHandoff(initInstalls));
  refreshStorage();
  onDestroy(afterHandoff(initLibrary));
  onDestroy(afterHandoff(initMoves));
  onDestroy(afterHandoff(initSources));
  onDestroy(initSourceProgress());
  onDestroy(afterHandoff(initUpdates));
  onDestroy(startStore(initSelfUpdate));
  onDestroy(afterHandoff(initMetadata));
  onDestroy(startStore(initDiscovery));
  onDestroy(afterHandoff(initAuth));
  onDestroy(initMessaging());
  onDestroy(afterHandoff(initHistory));
  onDestroy(startStore(initWatchlist));
  onDestroy(initScreenshots());
  onDestroy(initLaunchNavigation());
  onDestroy(afterHandoff(initLan));
  onDestroy(afterHandoff(initSocial));
  onDestroy(initSupport());
  onDestroy(afterHandoff(initPresence));
  onDestroy(afterHandoff(initSaveBackups));
  onDestroy(afterHandoff(initCollections));
  onDestroy(afterHandoff(initCloudSaves));
  onDestroy(afterHandoff(initMissingImages));
  onDestroy(initPendingLaunch());
  onDestroy(initProfileAccentSync());
  onDestroy(initLegalAcceptance());

  // A rejected session can unmount the shell with a game menu or dialog still open.
  // The next library may even have the same game id. Keep the first bootstrap's saved filters.
  const initialSession = get(userSession);
  onDestroy(userSession.subscribe((session) => {
    if (session === initialSession) return;
    const state = get(authState);
    if (state !== 'authenticated' && state !== 'guest' && state !== 'offline') return;
    libraryChoices.set(DEFAULT_CHOICES);
    closeGameMenu();
    closeGameProperties();
    closeMoveGame();
    closeSaveBackups();
    closeRedist();
    resetCrashes();
  }));

  const linksReady = $derived(
    !$showLegalAcceptance &&
      !$showTelemetryConsent &&
      ($authState === 'authenticated' || $authState === 'guest' || $authState === 'offline'),
  );
  $effect(() => setLinksReady(linksReady));
  // CloudConflictModal below is mounted under the same gate.
  $effect(() => setWindowReady(linksReady));
  // The sign-in settled: the screen it leads to (the shell, or the sign-in, legal or consent screen)
  // is drawn with its first data, so a seamless restart's curtain may lift off it.
  const shellDecided = $derived(!$bootSplash);
  $effect(() => setShellReady(shellDecided));

  onDestroy(refreshStorageOnFolderChange());
</script>

{#if $bigPictureActive && !$showLegalAcceptance && !$showTelemetryConsent && ($authState === 'authenticated' || $authState === 'guest' || $authState === 'offline')}
  <BigPictureShell />
  <UpdateOverlay />
{:else}
{#key $locale}
  <TitleBar />
  {#if $bootSplash}
    <div class="boot">
      <img class="boot-mark" src="/typhon.png" alt="" draggable="false" />
    </div>
  {:else if $showLegalAcceptance}
    <LegalAcceptanceScreen />
  {:else if $showTelemetryConsent}
    <TelemetryConsentScreen />
  {:else if $authState === 'authenticated' || $authState === 'guest' || $authState === 'offline'}
      <AppShell>
        {#if $route.name === 'library'}
          <Library />
        {:else if $route.name === 'catalog'}
          <Catalog />
        {:else if $route.name === 'game'}
          <GameDetails id={$route.params.id} />
        {:else if $route.name === 'downloads'}
          <Downloads />
        {:else if $route.name === 'sources'}
          <Sources />
        {:else if $route.name === 'installed'}
          <Installed />
        {:else if $route.name === 'diskusage'}
          <DiskUsage />
        {:else if $route.name === 'history'}
          <History />
        {:else if $route.name === 'lan'}
          <Lan />
        {:else if $route.name === 'friends'}
          <Friends tab={$route.params.tab} />
        {:else if $route.name === 'activity'}
          <Activity />
        {:else if $route.name === 'stats'}
          <Stats />
        {:else if $route.name === 'user'}
          <UserProfile username={$route.params.username} />
        {:else if $route.name === 'profile'}
          <Profile />
        {:else if $route.name === 'support'}
          <Support ticket={$route.params.ticket} view={$route.params.view} topic={$route.params.topic} subject={$route.params.subject} />
        {:else if $route.name === 'settings'}
          <Settings tab={$route.params.tab} />
        {:else if SHOWCASE && $route.name === 'showcase'}
          {#await loadShowcase() then Showcase}
            {#if Showcase}<Showcase />{/if}
          {/await}
        {/if}
      </AppShell>
      <ReleaseNotesModal />
      <MoveGameModal />
      <SaveBackupsModal />
      <GamePropertiesModal />
      <GameCrashModal />
      <RedistModal />
      {#if $leaveRequest}
        <ConfirmModal prompt={$leaveRequest.prompt()} onconfirm={confirmLeave} onclose={stayHere} errorText={(err) => codeText(err)} />
      {/if}
    <UpdateOverlay />
  {:else}
    <AuthScreen />
  {/if}
{/key}
{/if}

<!-- Over every screen once the sign-in has settled; from the first frame in a successor of a seamless
     restart, which takes the show over before its shell exists. -->
{#if shellDecided || $updateShow?.held}
  {#key $locale}<UpdateShow />{/key}
{/if}
<EmulatorNeededModal />
<BiosNeededModal />
<EmulatorBusyModal />
<!-- A launch in either mode may wait on it; shown once the player is past the sign-in screens. -->
{#if linksReady}<CloudConflictModal />{/if}

<style>
  .boot {
    display: flex;
    align-items: center;
    justify-content: center;
    height: calc(100vh - var(--titlebar-h));
    background: var(--bg);
  }

  .boot-mark {
    width: 5.6rem;
    height: 5.6rem;
    animation: pulse 1.4s var(--ease) infinite;
  }

  @keyframes pulse {
    0%,
    100% {
      opacity: 0.35;
    }
    50% {
      opacity: 1;
    }
  }
</style>
