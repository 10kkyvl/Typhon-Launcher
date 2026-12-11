import { describe, expect, it } from 'vitest';
import { frontendSources } from '../testing/sources';

/**
 * A Button or IconButton that cannot act now is held with a `reason` (focusable, aria-disabled,
 * described by why), not left natively disabled: a disabled button leaves the Tab order and says
 * nothing, and one pressed while it held focus drops that focus to the page. This guard counts, per
 * file of the main window, the `<Button` and `<IconButton` tags that carry `disabled` and no `reason`,
 * and holds each file to its pin. A file over its pin or missing from the table fails; a pin above
 * the file's count fails too, so a fixed site lowers its pin in the same commit.
 *
 * Limits: the markup is read as written. A `{...props}` spread that carries `disabled` is not seen, and
 * a `reason` that is always '' passes. Big Picture, the showcase and the test harnesses are not on
 * this path.
 */

interface Pin {
  count: number;
  why: string;
}

const PART_B_C = 'held-10 part B/C';

const PINNED: Record<string, Pin> = {
  'lib/components/BannerCropModal.svelte': { count: 1, why: 'Apply while the picture loads or failed to: nothing to wait for, the failure has its notice' },
  'lib/components/ScheduleEditor.svelte': {
    count: 2,
    why: 'a disabled settings row: its chips and time fields cannot take a reason yet (needs the kit), and no caller passes disabled',
  },
  'lib/components/Topbar.svelte': { count: 1, why: PART_B_C },
  'overlay/OverlayBrowser.svelte': { count: 3, why: PART_B_C },
  'overlay/OverlayGame.svelte': { count: 2, why: PART_B_C },
  'overlay/OverlayMusic.svelte': { count: 3, why: PART_B_C },
  'routes/auth/AuthScreen.svelte': { count: 2, why: PART_B_C },
  'routes/catalog/CatalogNotes.svelte': { count: 1, why: PART_B_C },
  'routes/catalog/CatalogResults.svelte': { count: 1, why: PART_B_C },
  'routes/friends/AddFriendModal.svelte': { count: 1, why: PART_B_C },
  'routes/friends/FriendCodeCard.svelte': { count: 2, why: PART_B_C },
  'routes/game/GameInstall.svelte': { count: 2, why: PART_B_C },
  'routes/game/LeadAction.svelte': { count: 1, why: PART_B_C },
  'routes/game/ReviewComposer.svelte': { count: 2, why: PART_B_C },
  'routes/history/History.svelte': { count: 1, why: PART_B_C },
  'routes/profile/ProfileAppearancePanel.svelte': { count: 4, why: PART_B_C },
  'routes/profile/ProfileHeader.svelte': { count: 2, why: PART_B_C },
  'routes/settings/AboutTab.svelte': { count: 1, why: PART_B_C },
  'routes/settings/AccentPicker.svelte': { count: 1, why: PART_B_C },
  'routes/settings/AppearanceTab.svelte': { count: 6, why: PART_B_C },
  'routes/settings/DiscordCard.svelte': { count: 2, why: PART_B_C },
  'routes/settings/DownloadsTab.svelte': { count: 1, why: PART_B_C },
  'routes/settings/EmulatorsCard.svelte': { count: 3, why: PART_B_C },
  'routes/settings/GeneralTab.svelte': { count: 2, why: PART_B_C },
  'routes/settings/LayoutEditor.svelte': { count: 4, why: PART_B_C },
  'routes/settings/LibraryCard.svelte': { count: 1, why: PART_B_C },
  'routes/settings/LibraryFoldersRow.svelte': { count: 1, why: PART_B_C },
  'routes/settings/LibraryLocationRow.svelte': { count: 2, why: PART_B_C },
  'routes/settings/ThemeTiles.svelte': { count: 1, why: PART_B_C },
  'routes/support/NewTicket.svelte': { count: 4, why: PART_B_C },
};

const OFF_PATH = (path: string) => path.startsWith('lib/bigpicture/') || path.startsWith('lib/testing/') || path.startsWith('routes/showcase/');

// Markup only: script and style blocks blanked.
function markup(text: string): string {
  return text.replace(/<(script|style)\b[\s\S]*?<\/\1>/g, (block) => block.replace(/[^\n]/g, ' '));
}

/** Every `<Button` / `<IconButton` tag of `text`, whole; a `>` inside braces or quotes does not end it. */
function buttonTags(text: string): string[] {
  const html = markup(text);
  const tags: string[] = [];
  for (const start of html.matchAll(/<(?:Button|IconButton)\b/g)) {
    let depth = 0;
    let quote = '';
    let end = start.index + start[0].length;
    for (; end < html.length; end += 1) {
      const c = html[end];
      if (quote) {
        if (c === quote) quote = '';
      } else if (depth === 0 && (c === '"' || c === "'")) quote = c;
      else if (c === '{') depth += 1;
      else if (c === '}') depth -= 1;
      else if (c === '>' && depth === 0) break;
    }
    tags.push(html.slice(start.index, end + 1));
  }
  return tags;
}

const attribute = (name: string) => new RegExp(`[\\s{]${name}(?=[\\s=}>/])`);
const DISABLED = attribute('disabled');
const REASON = attribute('reason');

/** The tags of `text` that are natively disabled with no reason. */
function unheld(text: string): number {
  return buttonTags(text).filter((tag) => DISABLED.test(tag) && !REASON.test(tag)).length;
}

function counts(): Record<string, number> {
  const out: Record<string, number> = {};
  for (const [path, text] of Object.entries(frontendSources)) {
    if (!path.endsWith('.svelte') || OFF_PATH(path)) continue;
    const found = unheld(text);
    if (found > 0) out[path] = found;
  }
  return out;
}

describe('held controls guard', () => {
  it('reads tags whole: multi-line, a `>` in braces, `{disabled}` and a bare `disabled`, and no aria-disabled', () => {
    expect(unheld('<Button\n  size="sm"\n  disabled={a > b}\n  onclick={go}\n>Go</Button>')).toBe(1);
    expect(unheld('<IconButton label="x" {disabled} />')).toBe(1);
    expect(unheld('<Button disabled>Go</Button>')).toBe(1);
    expect(unheld('<Button disabled={busy} reason={msg("modals.actionRunning")}>Go</Button>')).toBe(0);
    expect(unheld('<Button {disabled} {reason}>Go</Button>')).toBe(0);
    expect(unheld('<Button aria-disabled="true" data-disabled>Go</Button>')).toBe(0);
    expect(unheld('<ButtonGroup disabled />')).toBe(0);
    expect(unheld('<script>const x = "<Button disabled>";</script><p></p>')).toBe(0);
  });

  it('holds every file to its pin: none over it, none missing, no pin above its count', () => {
    const found = counts();
    const over = Object.entries(found)
      .filter(([path, count]) => count > (PINNED[path]?.count ?? 0))
      .map(([path, count]) => `${path}: ${count} natively disabled without a reason, pinned ${PINNED[path]?.count ?? 'nowhere'}`);
    const stale = Object.entries(PINNED)
      .filter(([path, pin]) => pin.count > (found[path] ?? 0))
      .map(([path, pin]) => `${path}: pinned ${pin.count}, found ${found[path] ?? 0}: lower the pin`);
    expect(over).toEqual([]);
    expect(stale).toEqual([]);
  });

  it('gives every pin a reason', () => {
    expect(Object.entries(PINNED).filter(([, pin]) => pin.count < 1 || !pin.why.trim())).toEqual([]);
  });
});
