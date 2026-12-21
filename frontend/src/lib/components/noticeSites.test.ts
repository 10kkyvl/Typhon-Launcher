import { describe, expect, it } from 'vitest';
import { frontendSources } from '../testing/sources';

type Site = [tone: string, announces: boolean | 'dynamic'];

/**
 * Which notices announce. A notice that reports something that has just happened (a load or a request
 * that failed, the connection going away) announces by its tone; one that states a standing fact of the
 * page it is rendered with does not (`announce={false}`): it is read in the flow of the page. A new
 * notice is added here with that decision; a tone or an announce set by an expression (or a spread) is
 * listed as 'dynamic', so the table says so instead of assuming the default. A source tripwire:
 * Notice.dom.test.ts proves the option.
 */
const SITES: Record<string, Site[]> = {
  'lib/components/ChatPanel.svelte': [
    ['danger', true],
    ['danger', true],
    ['warning', true],
    // The conversation cannot be written to: a fact of the conversation, shown whenever it is open.
    ['info', false],
    ['danger', true],
  ],
  // Names missing from the list and unread progress files are facts of the card; a failed load just happened.
  'lib/components/AchievementsCard.svelte': [
    ['warning', false],
    ['warning', false],
    ['danger', true],
  ],
  'lib/components/NetworkBanner.svelte': [['danger', true]],
  'lib/components/OfflineBanner.svelte': [['warning', true]],
  // The stable version on offer to a beta: a fact of the settings page.
  'lib/components/StableOffer.svelte': [['info', false]],
  // A state shown when the settings page opened is read with it; one that comes after is announced.
  'lib/components/UpdateBanner.svelte': [
    ['danger', 'dynamic'],
    ['info', 'dynamic'],
    // A seamless restart whose undo failed: Go refuses every update until the next start.
    ['danger', 'dynamic'],
    ['success', 'dynamic'],
    ['info', 'dynamic'],
  ],
  // The stored error of the last update, and the running game or the game's own move that holds an
  // update back, shown on every opening of the game.
  'lib/components/UpdateCard.svelte': [
    ['danger', false],
    ['info', false],
    ['info', false],
  ],
  'lib/components/SystemRequirements.svelte': [['danger', true]],
  'lib/components/SimilarReleases.svelte': [['danger', true]],
  // Advice for the chosen platform, also inside InstallModal and AddDownloadModal.
  'lib/components/EmulatorHint.svelte': [['warning', false]],
  // A fetch failed (the one the player asked for, or the one after a Start that found nothing waiting
  // in Go), or a fetch brought the files back and Start has to be pressed again: both just happened.
  'lib/components/AddDownloadModal.svelte': [
    ['danger', true],
    ['info', true],
    ['danger', true],
  ],
  // A folder that would not open and a download that left the list: both just happened.
  'lib/components/DownloadDetailsModal.svelte': [
    ['danger', true],
    ['info', true],
  ],
  'lib/components/AddImageModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // What is wrong with a checked feed is read with its preview; a failed check is said at its field.
  'lib/components/AddSourceModal.svelte': [
    ['warning', false],
    ['warning', false],
    ['warning', false],
  ],
  'lib/components/AvatarCropModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  'lib/components/BannerCropModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // The BIOS still missing after a check, and a failed read or open, just happened.
  'lib/components/BiosNeededModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // What each choice loses is read with the conflict; the cloud out of reach, details that failed to
  // load and a failed resolve or permission just happened.
  'lib/components/CloudConflictModal.svelte': [
    ['warning', true],
    ['warning', false],
    ['danger', true],
    ['danger', true],
  ],
  // A setting that was not saved just happened.
  'lib/components/CloudConsentModal.svelte': [['danger', true]],
  'lib/components/CloudDisableModal.svelte': [['danger', true]],
  // A failed read of the library's tags, and a failed save or delete of the collection, just happened.
  'lib/components/CollectionModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  'lib/components/DeleteAccountModal.svelte': [['danger', true]],
  'lib/components/EmulatorBusyModal.svelte': [['danger', true]],
  // A report that could not be collected just happened.
  'lib/components/GameCrashModal.svelte': [['danger', true]],
  // A refused status just happened.
  'lib/components/GameStatusModal.svelte': [['danger', true]],
  // A refused match, a failed look-up of the candidates and a failed search just happened.
  'lib/components/MetadataMatchModal.svelte': [
    ['danger', true],
    ['danger', true],
    ['danger', true],
  ],
  // A failed read of the library's tags and a refused save just happened.
  'lib/components/GameTagsModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // Why the launch needs an emulator is read with the prompt; a failed pick or save just happened.
  'lib/components/EmulatorNeededModal.svelte': [
    ['danger', false],
    ['danger', true],
  ],
  // A failed shortcut or Steam change is said by its toast; the notice in the list only keeps it on screen.
  'lib/components/GameProfiles.svelte': [
    ['danger', true],
    ['danger', false],
    ['danger', true],
  ],
  // The parts of GamePropertiesModal. A failed load (the candidates, the launch arguments), a wrapper
  // problem, the offer to keep a changed game and a refused change of a setting just happened: each is
  // said only here, no toast says it, so each announces.
  'lib/components/PropertiesExecutable.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  'lib/components/PropertiesLaunch.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  'lib/components/PropertiesCompat.svelte': [
    ['danger', true],
    ['warning', true],
    ['danger', true],
    ['danger', true],
  ],
  'lib/components/PropertiesPlaying.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  'lib/components/PropertiesSaves.svelte': [['danger', true]],
  // A package that could not be read and a refused action just happened.
  'lib/components/GenreNotice.svelte': [['danger', true]],
  'lib/components/InstallModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // InstallModal's parts. Too little space just happened; an install's stored warning and what deleting
  // seeded files does are read with the dialog; a stopped install just happened.
  'lib/components/InstallPlanStep.svelte': [['danger', true]],
  'lib/components/InstallOutcome.svelte': [
    ['warning', false],
    ['warning', false],
    ['danger', true],
  ],
  'lib/components/LegalDocumentModal.svelte': [['danger', true]],
  // Why the library is being set up is read with the dialog; a refused folder just happened.
  'lib/components/LibrarySetupModal.svelte': [
    ['info', false],
    ['danger', true],
  ],
  // That the move is safe is read with the dialog; a refused cancel and a failed move just happened (a
  // refused folder or start is said at the field).
  'lib/components/MoveGameModal.svelte': [
    ['danger', true],
    ['danger', true],
    ['info', false],
  ],
  // Nothing matched the spin, or the pick could not be started: both just happened.
  'lib/components/RandomGameModal.svelte': [
    ['warning', true],
    ['danger', true],
  ],
  // No runtimes on this platform, and a missing runtime, are facts of the system; a failed scan or read
  // just happened.
  'lib/components/RedistModal.svelte': [
    ['info', false],
    ['danger', true],
    ['danger', true],
    ['warning', false],
    ['warning', false],
  ],
  // A refused match or ignore, a failed look-up and a failed search: each has just happened.
  'lib/components/ReleaseMatchModal.svelte': [
    ['danger', true],
    ['danger', true],
    ['danger', true],
  ],
  // The game running or busy is a state of the game when the dialog opens; a failed read and a failed
  // removal just happened.
  'lib/components/RemoveGameModal.svelte': [
    ['danger', true],
    ['warning', false],
    ['warning', false],
    ['danger', true],
  ],
  // The saves view of the "Saves…" dialog and the game page, in its parts. A failure just happened; a
  // running game and large backups are facts of the list.
  'lib/components/GameSavesFolder.svelte': [['danger', true]],
  'lib/components/GameSavesBackups.svelte': [
    ['danger', true],
    ['danger', true],
    ['warning', false],
    ['warning', false],
  ],
  // The cloud copy's reason, its tone set by its state, is a fact of the copy; a failure just happened.
  'lib/components/GameSavesCloud.svelte': [
    ['dynamic', false],
    ['danger', true],
  ],
  // A save conflict of the game page's game: it comes once, with its details, and is said when it does.
  'lib/components/SaveConflictNotice.svelte': [['warning', true]],
  // An entry cut short is a fact of the entry; a failed load just happened.
  'lib/components/SentDataModal.svelte': [
    ['danger', true],
    ['warning', false],
  ],
  // A failed save of the sync consent just happened.
  'lib/components/SocialConsentScreen.svelte': [['danger', true]],
  // The source's last stored error is shown on every opening; a failed load just happened.
  'lib/components/SourceDetailsModal.svelte': [
    ['danger', false],
    ['danger', true],
  ],
  // Its releases, a block of the details dialog: a failed load just happened.
  'lib/components/SourceReleases.svelte': [['danger', true]],
  'lib/components/SourcesNoticeModal.svelte': [['danger', true]],
  // A block whose data failed to load; blocks of a newer launcher filling the layout, a standing fact.
  'lib/components/profile/BlockGrid.svelte': [['danger', true]],
  'lib/components/profile/BlockPicker.svelte': [['warning', false]],
  // The library's list that did not arrive, then the catalog ids of its games: each a read that failed.
  'lib/components/profile/GamePicker.svelte': [['danger', true], ['danger', true]],
  // The profile's figures and the feed's first page failed to load; a "Show more" failed.
  'routes/activity/Activity.svelte': [
    ['danger', true],
    ['danger', true],
    ['danger', true],
  ],
  'routes/auth/AuthScreen.svelte': [['danger', true]],
  // The catalog page, in its parts. The page fell back to a cached copy or its first page failed (one
  // notice, warning or danger); the picks that fell back or went stale.
  'routes/catalog/CatalogNotes.svelte': [
    ['dynamic', true],
    ['info', true],
    ['warning', true],
  ],
  // A next page failed.
  'routes/catalog/Catalog.svelte': [['danger', true]],
  // The disk usage page, in its parts. The scan failed (just happened).
  'routes/diskusage/DiskUsage.svelte': [['danger', true]],
  // The areas the scan just could not read.
  'routes/diskusage/UsageWarnings.svelte': [['danger', true]],
  // A send that failed and a lookup that failed, said in the dialog (just happened).
  'routes/friends/AddFriendModal.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // The code that could not be read (just happened).
  'routes/friends/FriendCodeCard.svelte': [['danger', true]],
  // The friends and the blocked list that could not be read (just happened); the safety advice of the
  // requests tab, read with it.
  'routes/friends/Friends.svelte': [
    ['danger', true],
    ['info', false],
    ['danger', true],
  ],
  // The downloads list that could not be read at startup, with its Retry: the failure just happened.
  'routes/downloads/Downloads.svelte': [['danger', true]],
  // Downloads held while a game runs: it starts and ends while the page is open.
  'routes/downloads/PlayThrottleBanner.svelte': [['info', true]],
  // The speed limit Go just refused, said in the popover the player is in.
  'routes/downloads/SpeedLimitControl.svelte': [['danger', true]],
  // The game page, in its parts. The downloads and the other versions failed to load (just happened).
  'routes/game/ReleasesPanel.svelte': [['danger', true]],
  'routes/game/GameOtherVersions.svelte': [['danger', true]],
  // The catalog read failed under a page its own download holds (just happened).
  'routes/game/GameDetails.svelte': [['danger', true]],
  // The stored error of the last download and the uninstalled game, shown on every opening.
  'routes/game/GameActions.svelte': [
    ['danger', false],
    ['info', false],
  ],
  // The metadata search running; "not found" or "failed" of the metadata, its tone set by which,
  // announced when a search ran while the page was open and read with the page when it opens on it.
  'routes/game/GameMetaNotice.svelte': [
    ['info', true],
    ['dynamic', 'dynamic'],
  ],
  'routes/game/GameReviews.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // The library folder missing is a state of the settings, not of this visit.
  'routes/game/GameScreenshots.svelte': [
    ['warning', false],
    ['danger', true],
  ],
  // A review hidden by moderation is a fact of the review.
  'routes/game/ReviewComposer.svelte': [
    ['danger', true],
    ['warning', false],
  ],
  // The reviews list fails on the same request and announces it with its Retry.
  'routes/game/ReviewSummary.svelte': [['danger', false]],
  // A refused report just happened.
  'routes/game/ReportReviewModal.svelte': [['danger', true]],
  // The history file could not be written: a state of the page, not an event of this visit. The first
  // read of the list failed: that just happened.
  'routes/history/History.svelte': [
    ['danger', false],
    ['danger', true],
  ],
  // The first read of the installed games failed: that just happened.
  'routes/installed/Installed.svelte': [['danger', true]],
  'routes/installed/InstalledStorage.svelte': [['danger', true]],
  // The first read that failed: it just happened. Sharing switched off: a standing fact of the screen.
  'routes/lan/Lan.svelte': [
    ['danger', true],
    ['info', false],
  ],
  // The collections and the library list that failed to load: each failure just happened.
  'routes/library/Library.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // The connection went; the figures and the showcase preview failed to load: each just happened.
  'routes/profile/Profile.svelte': [
    ['warning', true],
    ['danger', true],
    ['danger', true],
  ],
  // Where sources are fetched: a standing fact of the page; a failed first read of the list, with Retry.
  'routes/sources/Sources.svelte': [
    ['info', false],
    ['danger', true],
  ],
  'routes/stats/Stats.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // A failed first read of the section, with Retry; a failed reread over the list still shown.
  'routes/stats/StatsSessions.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  'routes/stats/StatsUnlocks.svelte': [
    ['danger', true],
    ['danger', true],
  ],
  // The art of the auto theme failed; the cover was refused; the worn frame was revoked before this visit.
  'routes/profile/ProfileAppearancePanel.svelte': [
    ['warning', true],
    ['danger', true],
    ['warning', false],
  ],
  // The connection went while the header's editor is open; a save was refused.
  'routes/profile/ProfileHeader.svelte': [
    ['warning', true],
    ['danger', true],
  ],
  // The connection went while the dialog is open; a save was refused.
  'routes/profile/ProfileSettingsModal.svelte': [
    ['warning', true],
    ['danger', true],
  ],
  'routes/settings/AboutTab.svelte': [
    ['danger', true],
    ['danger', true],
    // This build has no legal documents to show: a fact read with the card.
    ['info', false],
  ],
  'routes/settings/AppearanceTab.svelte': [
    // The stored theme's CSS breaks a later rule: a fact of the theme, shown whenever it is edited.
    ['warning', false],
    // The errors a kept trial updates at every edit: on screen, not announced while the user types.
    ['danger', false],
    ['danger', true],
  ],
  // A theme that could not be written just happened.
  'lib/components/ThemeTextImportModal.svelte': [['danger', true]],
  'routes/settings/DiscordCard.svelte': [
    ['danger', true],
    ['danger', true],
    ['warning', true],
    ['danger', true],
  ],
  'routes/settings/DownloadsTab.svelte': [['danger', true]],
  'routes/settings/EmulatorsCard.svelte': [
    ['danger', true],
    // A known hang of one emulator on this platform, shown with its row.
    ['warning', false],
    // Found paths the last Apply could not save: it has just happened.
    ['danger', true],
  ],
  'routes/settings/GeneralTab.svelte': [
    // A failed overlay inside the row's status region, which says the change itself.
    ['danger', false],
    ['danger', true],
  ],
  'routes/settings/LibraryFoldersRow.svelte': [['danger', true]],
  'routes/settings/LibraryLocationRow.svelte': [['danger', true]],
  'routes/settings/NetworkSettingsCard.svelte': [
    ['danger', true],
    ['warning', true],
    // What the proxy mode turns off, shown with the proxy fields.
    ['warning', false],
    // Who resolves tracker names behind the proxy: a standing fact beside the warning.
    ['info', false],
    ['dynamic', true],
    ['danger', true],
  ],
  // The limits failed to load and a send was refused: both just happened. A request the player left
  // unsent, offered when a way in with a prefill opens the form: a fact read with the form; offered
  // later, by a send that failed while the form was open, it is announced.
  'routes/support/NewTicket.svelte': [
    ['danger', true],
    ['info', 'dynamic'],
    ['danger', true],
  ],
  'routes/support/TicketList.svelte': [['danger', true]],
  // The request failed to load; the limits of a reply did; a reply was refused for a reason other than its text.
  'routes/support/TicketView.svelte': [
    ['danger', true],
    ['danger', true],
    ['danger', true],
  ],
  // A page of the list failed, the first or a later one.
  'routes/user/UserCommonModal.svelte': [['danger', true]],
  // An unblock that just failed; the profile failed to load; a closed or a friends-only profile is a
  // standing fact of the page.
  'routes/user/UserProfile.svelte': [
    ['danger', true],
    ['danger', true],
    ['info', false],
    ['info', false],
  ],
};

// The attributes of a tag up to its closing `>`, skipping what sits inside quotes and braces, so an
// arrow function or a comparison in an expression does not end the tag. A spread is `{...}` by name.
function attributes(source: string, from: number): Map<string, string> {
  const out = new Map<string, string>();
  let i = from;
  while (i < source.length && source[i] !== '>' && !(source[i] === '/' && source[i + 1] === '>')) {
    if (/\s/.test(source[i])) {
      i++;
      continue;
    }
    const start = i;
    let name = '';
    if (source[i] === '{') {
      name = '{...}';
    } else {
      while (i < source.length && !/[\s=>/{]/.test(source[i])) i++;
      name = source.slice(start, i);
      if (source[i] !== '=') {
        out.set(name, 'true');
        continue;
      }
      i++;
    }
    const valueStart = i;
    if (source[i] === '"' || source[i] === "'") {
      const quote = source[i];
      i = source.indexOf(quote, i + 1) + 1;
    } else if (source[i] === '{') {
      let depth = 0;
      let quote = '';
      for (; i < source.length; i++) {
        const c = source[i];
        if (quote) {
          if (c === '\\') i++;
          else if (c === quote) quote = '';
        } else if (c === '"' || c === "'" || c === '`') quote = c;
        else if (c === '{') depth++;
        else if (c === '}' && --depth === 0) break;
      }
      i++;
    } else {
      while (i < source.length && !/[\s>]/.test(source[i])) i++;
    }
    out.set(name, source.slice(valueStart, i));
  }
  return out;
}

function notices(source: string): Site[] {
  const out: Site[] = [];
  for (const m of source.matchAll(/<Notice\b/g)) {
    const attrs = attributes(source, (m.index as number) + m[0].length);
    const spread = attrs.has('{...}');
    const tone = attrs.get('tone');
    const announce = attrs.get('announce');
    out.push([
      spread || (tone !== undefined && !/^"\w+"$/.test(tone)) ? 'dynamic' : (tone?.slice(1, -1) ?? 'info'),
      spread || (announce !== undefined && !/^\{(true|false)\}$/.test(announce)) ? 'dynamic' : announce !== '{false}',
    ]);
  }
  return out;
}

// The component showcase (dev-only page, never shipped) draws a notice of every tone and announce as
// samples: none of them reports anything that happened.
const SAMPLES = 'routes/showcase/';

function sites(): Record<string, Site[]> {
  const out: Record<string, Site[]> = {};
  for (const [path, source] of Object.entries(frontendSources)) {
    if (!path.endsWith('.svelte') || path.startsWith(SAMPLES)) continue;
    for (const site of notices(source)) (out[path] ??= []).push(site);
  }
  return out;
}

describe('notices', () => {
  it('announce what has just happened and leave standing facts to the flow of the page', () => {
    expect(sites()).toEqual(SITES);
  });

  it('are read whole, past the `>` of an arrow function in an attribute', () => {
    expect(notices('<Notice tone="warning" onclose={() => (shown = false)} announce={false}>text</Notice>')).toEqual([['warning', false]]);
  });

  it('name a tone or an announce set by an expression as dynamic, not as a default', () => {
    expect(notices('<Notice tone={kind} announce={quiet}>text</Notice>')).toEqual([['dynamic', 'dynamic']]);
    expect(notices('<Notice\n  tone="danger"\n  {...rest}\n>text</Notice>')).toEqual([['dynamic', 'dynamic']]);
  });
});
