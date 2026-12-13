import { describe, expect, it } from 'vitest';

// libraryErrorText and codeText say Go's words for a code alone, and for a library or emulator code those
// words are a clause that does not say what failed. A failure is said with its action (actionErrorText) or,
// when it can land after its surface is gone, with an action that names its target (lateErrorText,
// lateGameErrorText). markError says the favourites limit in its own sentence and any other code after its
// action. Every call is pinned where it stands, so a call put back into a listed file is met too.
const sources = import.meta.glob<string>(['../../**/*.svelte', '../../**/*.ts', '!../../**/*.test.ts', '!../../**/node_modules/**'], {
  query: '?raw',
  import: 'default',
  eager: true,
});

// overlayReason (routes/settings/settingsPage.svelte.ts) is codeText with no fallback under the settings' name.
const ALONE = /\b(libraryErrorText|markError|codeText|overlayReason)\s*\(/g;
// Under another name a call is not met at all: an aliased import of any of them fails by itself.
const ALIASED = /import\s*(?:type\s+)?\{[^}]*\b(?:libraryErrorText|markError|codeText|overlayReason)\s+as\s+\w+/;

/** A call with its formatting folded: one space for any whitespace, none after the name or an opening parenthesis, and no trailing comma. */
function folded(call: string): string {
  return call
    .replace(/\s+/g, ' ')
    .replace(/^(\w+) \(/, '$1(')
    .replace(/\( /g, '(')
    .replace(/,? \)|,\)/g, ')');
}

/** Every call of the three functions in `source`, as written with its formatting folded; definitions are not calls. */
function callsIn(source: string): string[] {
  const calls: string[] = [];
  for (const found of source.matchAll(ALONE)) {
    if (/function\s+$/.test(source.slice(0, found.index))) continue;
    let depth = 0;
    let end = found.index + found[0].length - 1;
    for (; end < source.length; end++) {
      if (source[end] === '(') depth++;
      else if (source[end] === ')' && --depth === 0) break;
    }
    calls.push(folded(source.slice(found.index, end + 1)));
  }
  return calls;
}

const LOADED = 'the games list that did not arrive: GetGames answers no code, the notice says its own sentence';
const SITES: Record<string, { calls: string[]; why: string }> = {
  '../services/library.ts': {
    calls: ["libraryErrorText(err, '')", "libraryErrorText(first, '')"],
    why: 'the installer notice and the cloud wait: a code matched first, whose words are a whole sentence',
  },
  '../components/CollectionModal.svelte': { calls: ['libraryErrorText(err, fallback)'], why: "a refused name: the name field's error, under its label" },
  '../../routes/installed/InstalledAddGame.svelte': {
    calls: ['libraryErrorText(err, action)'],
    why: "a refusal about the chosen file (ABOUT_THE_FILE): the executable field's error, under its label",
  },
  '../../routes/installed/InstalledList.svelte': {
    calls: ["libraryErrorText(status.lastError, '')"],
    why: 'the reason of a broken game, said after its row\'s "The game does not start:"',
  },
  '../../routes/installed/Installed.svelte': { calls: ["libraryErrorText($libraryLoadError, msg('library.loadFailedText'))"], why: LOADED },
  '../../routes/library/Library.svelte': { calls: ["libraryErrorText($libraryLoadError, msg('library.loadFailedText'))"], why: LOADED },
  '../components/profile/GamePicker.svelte': { calls: ["libraryErrorText($libraryLoadError, msg('library.loadFailedText'))"], why: LOADED },
  '../../routes/game/gamePageData.svelte.ts': {
    calls: ["markError(err, msg('games.errorWineStatusFailed'))", 'markError(err, fallback)', "markError(err, msg('games.errorRequiresSteamFailed'))"],
    why: "the game page's own toasts: the action, then the reason; the favourites limit in its sentence",
  },
  '../../App.svelte': { calls: ['codeText(err)'], why: "the leave confirmation: said under the dialog's question, which names the action" },
  '../components/ConfirmModal.svelte': {
    calls: ['codeText(err)'],
    why: "the default errorText, said under the dialog's question; ConfirmModal.callers.test.ts holds the callers that must pass their own",
  },
  '../../routes/settings/settingsPage.svelte.ts': {
    calls: ["codeText(err, '')", 'overlayReason(err)', 'overlayReason(err)'],
    why: 'overlayReason, and the reasons put into "Could not apply the overlay setting: {reason}" and "Could not save the schedule: {reason}"',
  },
  '../../routes/settings/GeneralTab.svelte': {
    calls: ['overlayReason(error)', 'overlayReason(err)'],
    why: 'the overlay\'s own status row (a hotkey\'s failure other than a key another program holds), and the reason put into "Could not apply the screenshot setting: {reason}"',
  },
  '../stores/screenshots.ts': { calls: ["codeText(failed.error, '')"], why: 'the reason put into "Could not save the screenshot: {reason}"' },
  '../../overlay/OverlayBrowser.svelte': {
    calls: ["codeText(err, msg('overlay.browserFailed'))"],
    why: 'the reason put into "Browser: {reason}"',
  },
  '../../routes/downloads/SpeedLimitControl.svelte': { calls: ["codeText(err, '')"], why: 'the reason put into "The limit was not saved: {reason}"' },
  '../../routes/downloads/DownloadsActions.svelte': {
    calls: ["codeText(err, '')"],
    why: 'the reason put into "The number of simultaneous downloads was not saved: {reason}"',
  },
};

// Outside the i18n module and this module, an inline `hasMessage(code) ? msg(code)`
// says a code's words alone just as the three functions do. Every file that asks hasMessage is pinned with
// the number of its asks and why the words it says may stand there.
const INLINE_EXEMPT = /^\.\.\/i18n\/|^\.\/errors\.ts$/;
const TABLE = "a key read from the domain's own table, the reason said in its own row or sentence";
const INLINE: Record<string, { count: number; why: string }> = {
  '../savebackup/messages.ts': {
    count: 1,
    why: "saveBackupCodeText: savebackup codes are whole sentences, and backupNotice puts any reason after its action; open: a library clause it passes is said alone in GameSaves' list, folder and backup errors (not reached in fix-10)",
  },
  '../redist/messages.ts': { count: 2, why: "the redist result row names the component; crashReasonText reads the crash table's key" },
  '../cloudsaves/messages.ts': { count: 1, why: 'cloudCodeText: only cloud codes, whole sentences that name the sync they are about' },
  '../diskusage/usage.ts': { count: 2, why: TABLE },
  '../gamemode/gamemode.ts': { count: 1, why: 'gamemode codes open with "Game mode:" themselves' },
  '../network/networkText.ts': {
    count: 1,
    why: "rawCodeText: a settings code said alone in the network card's own places, each under what it is about (the route's notice, the interface list, the password field, the proxy check's result); the toasts and the save say it after their action through networkActionErrorText",
  },
  '../game/compatMode.ts': { count: 2, why: "a preset's label and a wrapper problem, read from their own tables in the compatibility panel" },
  '../game/propertiesErrors.ts': { count: 1, why: 'propertiesErrorText: chooses actionErrorText for a worded code' },
  '../social/chatErrors.ts': { count: 1, why: 'chat codes, whole sentences said in the chat' },
  '../components/GameStatusModal.svelte': { count: 1, why: 'composes the reason after its action' },
  '../components/SocialConsentScreen.svelte': { count: 1, why: 'the reason put into "Failed to enable sync: {reason}"' },
  '../components/EmulatorNeededModal.svelte': { count: 1, why: "the reason under the dialog's title, which names the emulator that is needed" },
  '../components/GamePropertiesModal.svelte': {
    count: 1,
    why: 'the reason of a game-mode row in the late toast "«{title}»: not saved — {row} ({reason})", where the title and the row name what failed',
  },
  '../../routes/settings/EmulatorsCard.svelte': { count: 1, why: "an unavailable emulator's reason, said in its platform's row" },
  '../../routes/stats/Stats.svelte': { count: 1, why: 'the reason put into "Could not load statistics: {reason}"' },
};

/** The number of hasMessage asks in each source outside the exempt modules. */
function inlineAsks(all: Record<string, string>): Record<string, number> {
  return Object.fromEntries(
    Object.entries(all)
      .filter(([path]) => !INLINE_EXEMPT.test(path))
      .map(([path, source]) => [path, (source.match(/\bhasMessage\(/g) ?? []).length] as const)
      .filter(([, count]) => count > 0),
  );
}

describe("a code's words alone", () => {
  it('are not asked for inline outside the pinned files', () => {
    expect(inlineAsks(sources)).toEqual(Object.fromEntries(Object.entries(INLINE).map(([path, { count }]) => [path, count])));
  });

  it('meets a new inline ask', () => {
    const added = { ...sources, '../components/New.svelte': 'const text = hasMessage(code) ? msg(code) : fallback;' };
    expect(inlineAsks(added)['../components/New.svelte']).toBe(1);
  });


  it('finds every call and no definition', () => {
    expect(callsIn("export function codeText(err: unknown) {}\nconst a = libraryErrorText(err,\n  msg('x', { a: f(1) }));")).toEqual([
      "libraryErrorText(err, msg('x', { a: f(1) }))",
    ]);
  });

  it('folds a space before the parenthesis and a trailing comma, so a reformat keeps the pin and a spaced call is met', () => {
    expect(callsIn("codeText (err)\ntoast(\n  markError(\n    err,\n    msg('x'),\n  ),\n);")).toEqual(["codeText(err)", "markError(err, msg('x'))"]);
  });

  it('meets no aliased import of the three', () => {
    expect(ALIASED.test("import { msg, codeText as say } from '../i18n';")).toBe(true);
    expect(ALIASED.test("import { codeText, msg } from '../i18n';")).toBe(false);
    expect(Object.entries(sources).filter(([, source]) => ALIASED.test(source)).map(([path]) => path)).toEqual([]);
  });

  it('are said only at the pinned calls, where the place names what failed or the code is a sentence', () => {
    const found = Object.fromEntries(
      Object.entries(sources)
        .map(([path, source]) => [path, callsIn(source)] as const)
        .filter(([, calls]) => calls.length > 0),
    );
    expect(found).toEqual(Object.fromEntries(Object.entries(SITES).map(([path, { calls }]) => [path, calls])));
  });

  // Big Picture said a code's words alone inline; it says them through actionErrorText now.
  it('are not inlined in Big Picture', () => {
    const inline = Object.entries(sources)
      .filter(([path, source]) => path.startsWith('../bigpicture/') && /\bhasMessage\(/.test(source))
      .map(([path]) => path);
    expect(inline).toEqual([]);
  });
});
