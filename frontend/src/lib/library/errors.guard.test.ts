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

const ALONE = /\b(libraryErrorText|markError|codeText)\(/g;

/** Every call of the three functions in `source`, as written with its whitespace folded; definitions are not calls. */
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
    calls.push(source.slice(found.index, end + 1).replace(/\s+/g, ' '));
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
  '../components/SourcesNoticeModal.svelte': {
    calls: ["codeText(err, msg('state.settingsSaveFailed'))"],
    why: 'a settings save refused in the open notice dialog, said under its confirm',
  },
  '../../routes/settings/settingsPage.svelte.ts': {
    calls: ["codeText(err, '')"],
    why: "overlayReason: the reason of a failed overlay, screenshot or schedule save, said in that setting's row or sentence",
  },
  '../../routes/downloads/SpeedLimitControl.svelte': { calls: ["codeText(err, '')"], why: 'the reason put into "The limit was not saved: {reason}"' },
  '../../routes/downloads/DownloadsActions.svelte': {
    calls: ["codeText(err, '')"],
    why: 'the reason put into "The number of simultaneous downloads was not saved: {reason}"',
  },
};

describe("a code's words alone", () => {
  it('finds every call and no definition', () => {
    expect(callsIn("export function codeText(err: unknown) {}\nconst a = libraryErrorText(err,\n  msg('x', { a: f(1) }));")).toEqual([
      "libraryErrorText(err, msg('x', { a: f(1) }))",
    ]);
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
