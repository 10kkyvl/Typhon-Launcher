import { tick } from 'svelte';
import { screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { libraryGames } from '../../stores/library';
import { igdbIdsOf } from '../../services/profile';
import { locale, msg } from '../../i18n';
import { calls, resetBindings } from '../../testing/fakeBinding';
import { renderDom } from '../../testing/dom';
import type { ProfileBlock } from '../../services/account';
import { libraryGame } from './blocksTesting';
import BlockSettings from './BlockSettings.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../../testing/dom')).wailsRuntime());
vi.mock('../../services/backend', () => ({ inWails: true }));
vi.mock('../../../../bindings/typhon/internal/account', async (original) => (await import('./blocksTesting')).fakeService(await original(), 'account'));
vi.mock('../../../../bindings/typhon/internal/library', async (original) => (await import('./blocksTesting')).fakeService(await original(), 'library'));
vi.mock('../../../../bindings/typhon/internal/profile', async (original) => (await import('./blocksTesting')).fakeService(await original(), 'profile'));
vi.mock('../../services/account', async (original) => (await import('./blocksTesting')).wholeService(await original()));
vi.mock('../../services/library', async (original) => (await import('./blocksTesting')).wholeService(await original()));
vi.mock('../../services/profile', async (original) => (await import('./blocksTesting')).wholeService(await original()));

beforeEach(() => {
  locale.set('en');
  resetBindings();
  vi.mocked(igdbIdsOf).mockReset();
  vi.mocked(igdbIdsOf).mockResolvedValue({});
  libraryGames.set([libraryGame('a', 'Picked One')]);
});

afterEach(() => {
  libraryGames.set([]);
  expect(calls).toEqual([]);
});

/** The settings of a block whose page applies every change, as the profile page does. */
function applied(start: ProfileBlock) {
  let current = start;
  const drafts: string[] = [];
  const view = renderDom(BlockSettings, {
    block: current,
    layout: { version: 1, blocks: [current] },
    titleOf: (id: number) => `Game ${id}`,
    onconfig: (patch: Record<string, unknown>) => {
      drafts.push(JSON.stringify(patch));
      current = { ...current, config: { ...current.config, ...patch } };
      void view.rerender({ block: current, layout: { version: 1, blocks: [current] } });
    },
    onremember: vi.fn(),
    onremove: vi.fn(),
    onclose: vi.fn(),
  });
  return { ...view, config: () => current.config, drafts };
}

const settle = async () => {
  await tick();
  await new Promise((resolve) => setTimeout(resolve, 0));
  await tick();
};

/**
 * A field the browser edits: what the player's keys and the IME put in goes in through the element's
 * own setter, as the browser's editing does; every `value =` the page makes is recorded.
 */
function edited(field: HTMLInputElement | HTMLTextAreaElement) {
  const own = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), 'value');
  if (!own?.get || !own.set) throw new Error('the field has no value accessor');
  const { get, set } = own;
  const writes: string[] = [];
  Object.defineProperty(field, 'value', {
    configurable: true,
    get() {
      return get.call(field);
    },
    set(next: string) {
      writes.push(next);
      set.call(field, next);
    },
  });
  /** The browser's edit: the new text and the caret after it, then the input event. */
  const input = (next: string, caret: number, inputType: string, data: string | null) => {
    set.call(field, next);
    field.setSelectionRange(caret, caret);
    field.dispatchEvent(new InputEvent('input', { bubbles: true, inputType, data }));
  };
  return {
    writes,
    /** One step of an open composition: the marked text now in the field. */
    mark: async (next: string, caret = next.length) => {
      input(next, caret, 'insertCompositionText', null);
      await settle();
    },
    start: async () => {
      field.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true, data: '' }));
      await settle();
    },
    end: async (data: string) => {
      field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data }));
      await settle();
    },
    type: async (next: string, caret: number) => {
      input(next, caret, 'insertText', null);
      await settle();
    },
  };
}

const title = () => screen.getByRole('textbox', { name: msg('profile.textTitle') }) as HTMLInputElement;
const caption = () => screen.getByRole('textbox', { name: msg('profile.pinnedCaption') }) as HTMLTextAreaElement;

// jsdom runs no IME: a composition is played as the browser sends it (compositionstart, an input per
// change of the marked text, compositionend), the text going in through the element's own setter.
describe('a text typed through an IME', () => {
  it('is left alone while the marked text passes the limit, and the hanzi it commits is kept', async () => {
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: 'a'.repeat(37), body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zh', 'zho', 'zhon', 'zhong']) await ime.mark(`${'a'.repeat(37)}${marked}`);
    expect({ field: field.value, draft: config().title, writes: ime.writes }).toEqual({ field: `${'a'.repeat(37)}zhong`, draft: 'a'.repeat(37), writes: [] });

    await ime.mark(`${'a'.repeat(37)}中`);
    await ime.end('中');
    expect({ field: field.value, draft: config().title, writes: ime.writes }).toEqual({ field: `${'a'.repeat(37)}中`, draft: `${'a'.repeat(37)}中`, writes: [] });
  });

  it('takes Japanese romaji on its way to kana and kanji the same way', async () => {
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: 'a'.repeat(37), body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['k', 'か', 'かn', 'かん', 'かんj', 'かんじ']) await ime.mark(`${'a'.repeat(37)}${marked}`);
    expect({ field: field.value, draft: config().title }).toEqual({ field: `${'a'.repeat(37)}かんじ`, draft: 'a'.repeat(37) });

    await ime.mark(`${'a'.repeat(37)}漢字`);
    await ime.end('漢字');
    expect({ field: field.value, draft: config().title, writes: ime.writes }).toEqual({ field: `${'a'.repeat(37)}漢字`, draft: `${'a'.repeat(37)}漢字`, writes: [] });
  });

  it('cuts a commit that does not fit once, at the commit', async () => {
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: `${'a'.repeat(35)}END`, body: 'B' } });
    const field = title();
    field.focus();
    field.setSelectionRange(35, 35);
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zh', 'zhong', 'zhongw', 'zhongwen', '中文', '中文字']) await ime.mark(`${'a'.repeat(35)}${marked}END`, 35 + marked.length);
    expect({ draft: config().title, writes: ime.writes }).toEqual({ draft: `${'a'.repeat(35)}END`, writes: [] });

    await ime.end('中文字');
    expect({ field: field.value, draft: config().title, writes: ime.writes }).toEqual({
      field: `${'a'.repeat(35)}中文END`,
      draft: `${'a'.repeat(35)}中文END`,
      writes: [`${'a'.repeat(35)}中文END`],
    });
  });

  it('below the limit, writes nothing of the marked text to the draft and never rewrites the field', async () => {
    const { config, drafts } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: 'ab' } });
    const field = caption();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['n', 'ni', 'nih', 'niha', 'nihao', '你好']) await ime.mark(`ab${marked}`);
    expect({ draft: config().caption, drafts }).toEqual({ draft: 'ab', drafts: [] });

    await ime.end('你好');
    expect({ field: field.value, draft: config().caption, writes: ime.writes }).toEqual({ field: 'ab你好', draft: 'ab你好', writes: [] });
  });

  it('a composition given up leaves the draft as it was', async () => {
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: 'a'.repeat(39), body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    await ime.mark(`${'a'.repeat(39)}zhong`);
    await ime.mark('a'.repeat(39));
    await ime.end('');
    expect({ field: field.value, draft: config().title, drafts, writes: ime.writes }).toEqual({ field: 'a'.repeat(39), draft: 'a'.repeat(39), drafts: [], writes: [] });
  });
});

// Svelte puts the caret back where it stood in the text before the cut; the settings put it after what
// they kept, and leave a field that needed no cut untouched (a written `value` drops its undo history).
describe('the caret of a text held to its limit', () => {
  const caret = (field: HTMLInputElement | HTMLTextAreaElement) => [field.selectionStart, field.selectionEnd];

  it('stands after what was kept of a paste cut in the middle, not past the text after it', async () => {
    const { user, config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: `${'a'.repeat(130)}END` } });
    const field = caption();
    field.focus();
    field.setSelectionRange(130, 130);

    await user.paste('z'.repeat(10));
    await vi.waitFor(() => expect(config().caption).toBe(`${'a'.repeat(130)}${'z'.repeat(7)}END`));
    await settle();
    expect({ field: field.value, caret: caret(field) }).toEqual({ field: config().caption, caret: [137, 137] });
  });

  it('does not move when a full field refuses a key in the middle', async () => {
    const full = 'a'.repeat(140);
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: full } });
    const field = caption();
    field.focus();
    const keys = edited(field);

    for (let press = 0; press < 3; press++) await keys.type(`${'a'.repeat(70)}x${'a'.repeat(70)}`, 71);
    expect({ field: field.value, draft: config().caption, caret: caret(field) }).toEqual({ field: full, draft: full, caret: [70, 70] });
  });

  it('stands after a letter its accent was composed into', async () => {
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: 'abEND', body: 'B' } });
    const field = title();
    field.focus();
    const keys = edited(field);

    await keys.type('abéEND', 4);
    expect({ field: field.value, draft: config().title, caret: caret(field) }).toEqual({ field: 'abéEND', draft: 'abéEND', caret: [3, 3] });
  });

  it('stands after what was kept of a commit cut at the end of a composition', async () => {
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: `${'a'.repeat(35)}END`, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    await ime.mark(`${'a'.repeat(35)}中文字END`, 38);
    await ime.end('中文字');
    expect({ field: field.value, draft: config().title, caret: caret(field) }).toEqual({ field: `${'a'.repeat(35)}中文END`, draft: `${'a'.repeat(35)}中文END`, caret: [37, 37] });
  });

  it('does not move when a full field refuses a key equal to the letter after the caret', async () => {
    const full = `${'a'.repeat(135)}hello`;
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: full } });
    const field = caption();
    field.focus();
    const keys = edited(field);

    // The caret between the two l's of "hello" (138), "l" typed.
    await keys.type(`${'a'.repeat(135)}helllo`, 139);
    expect({ field: field.value, draft: config().caption, caret: caret(field) }).toEqual({ field: full, draft: full, caret: [138, 138] });
  });

  it('stands after what was kept of a paste whose letters repeat the text after it', async () => {
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: `${'a'.repeat(130)}END` } });
    const field = caption();
    field.focus();
    const keys = edited(field);

    await keys.type(`${'a'.repeat(130)}${'E'.repeat(10)}END`, 140);
    expect({ draft: config().caption, caret: caret(field) }).toEqual({ draft: `${'a'.repeat(130)}${'E'.repeat(7)}END`, caret: [137, 137] });
  });

  it('stands after what was kept of a paste over a selection', async () => {
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: `${'a'.repeat(130)}XYZEND` } });
    const field = caption();
    field.focus();
    const keys = edited(field);

    // "XYZ" (130 to 133) selected and replaced by twenty "q".
    await keys.type(`${'a'.repeat(130)}${'q'.repeat(20)}END`, 150);
    expect({ field: field.value, draft: config().caption, caret: caret(field) }).toEqual({
      field: `${'a'.repeat(130)}${'q'.repeat(7)}END`,
      draft: `${'a'.repeat(130)}${'q'.repeat(7)}END`,
      caret: [137, 137],
    });
  });

  it('a key or a paste below the limit leaves the field as the browser edited it: nothing is written to it', async () => {
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: 'abc' } });
    const field = caption();
    field.focus();
    const keys = edited(field);

    await keys.type('abxc', 3);
    await keys.type('abxyc', 4);
    await keys.type('abxy😀😀c', 8);
    expect({ field: field.value, draft: config().caption, caret: caret(field), writes: keys.writes }).toEqual({ field: 'abxy😀😀c', draft: 'abxy😀😀c', caret: [8, 8], writes: [] });
  });
});
