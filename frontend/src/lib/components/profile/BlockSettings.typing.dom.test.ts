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
  const input = (next: string, caret: number, inputType: string, data: string | null, isComposing = false) => {
    set.call(field, next);
    field.setSelectionRange(caret, caret);
    field.dispatchEvent(new InputEvent('input', { bubbles: true, inputType, data, isComposing }));
  };
  const flushed = async () => {
    await Promise.resolve();
    await tick();
  };
  return {
    writes,
    /** One step of an open composition: the marked text now in the field. */
    mark: async (next: string, caret = next.length) => {
      input(next, caret, 'insertCompositionText', null, true);
      await settle();
    },
    start: async () => {
      field.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true, data: '' }));
      await settle();
    },
    /** compositionend, then the tasks after it. */
    end: async (data: string) => {
      field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data }));
      await settle();
    },
    /**
     * WebKit's order: compositionend while the field still holds the marked text, the page's microtasks,
     * then in the same task the engine's own edit of the field (the commit in place of the marked text,
     * or the marked text taken out) and its input, no longer composing; `silent`, the edit without an
     * input. `seen` looks at the page between the two.
     */
    endBeforeEdit: async (data: string, edit: { next: string; caret: number; inputType: string; silent?: boolean }, seen?: () => void) => {
      field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data }));
      await flushed();
      seen?.();
      if (edit.silent) {
        set.call(field, edit.next);
        field.setSelectionRange(edit.caret, edit.caret);
      } else {
        input(edit.next, edit.caret, edit.inputType, data || null);
      }
      await settle();
    },
    /**
     * compositionend and the next composition's start in one task, as a Korean IME ends a syllable;
     * with `edit`, the engine puts the commit in between (WebKit's order).
     */
    endAndStart: async (data: string, edit?: { next: string; caret: number }) => {
      field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data }));
      await flushed();
      if (edit) input(edit.next, edit.caret, 'insertFromComposition', data);
      await flushed();
      field.dispatchEvent(new CompositionEvent('compositionstart', { bubbles: true, data: '' }));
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

// jsdom runs no IME: a composition is played as the browser sends it, the text going in through the
// element's own setter. Two orders:
// Chromium / WebView2 (the Windows view): compositionstart; an input per change of the marked text
// (isComposing, insertCompositionText), the last one carrying the commit; compositionend; no input
// after it.
// WebKit (the macOS view): compositionstart; an input per change of the marked text; compositionend
// while the field still holds the marked text; then, in the same task after the page's microtasks, the
// engine puts the commit in place of the marked text (or takes it out on a cancel) and sends an input
// that is no longer composing (insertFromComposition, deleteCompositionText).
describe('a text typed through an IME', () => {
  // Chromium: start, input z…zhong, input 中, compositionend 中.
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

  // Chromium: start, input k…かんじ, input 漢字, compositionend 漢字.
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

  // Chromium: start, input z…中文字 between the text and "END", compositionend 中文字.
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

  // Chromium: start, input n…你好, compositionend 你好.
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

  // Chromium, Escape: start, input zhong, input taking the marked text out, compositionend with nothing.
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

  // WebKit: start, input z…zhong, compositionend 中 (the field still "…zhong"), then the engine puts 中
  // in place of "zhong" and sends insertFromComposition.
  it('in WebKit order, takes the commit the engine puts in after compositionend, never the marked Latin', async () => {
    const a37 = 'a'.repeat(37);
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a37, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);
    let between: unknown;

    await ime.start();
    for (const marked of ['z', 'zh', 'zho', 'zhon', 'zhong']) await ime.mark(`${a37}${marked}`);
    await ime.endBeforeEdit('中', { next: `${a37}中`, caret: 38, inputType: 'insertFromComposition' }, () => {
      between = { field: field.value, draft: config().title, writes: [...ime.writes] };
    });
    expect({ between, field: field.value, draft: config().title, drafts, writes: ime.writes }).toEqual({
      between: { field: `${a37}zhong`, draft: a37, writes: [] },
      field: `${a37}中`,
      draft: `${a37}中`,
      drafts: [JSON.stringify({ title: `${a37}中` })],
      writes: [],
    });
  });

  // WebKit: start, input z…zhongwen between the text and "END", compositionend 中文字, then the engine
  // puts 中文字 in place of "zhongwen" and sends insertFromComposition.
  it('in WebKit order, cuts a commit that does not fit once, after the engine has put it in', async () => {
    const a35 = 'a'.repeat(35);
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: `${a35}END`, body: 'B' } });
    const field = title();
    field.focus();
    field.setSelectionRange(35, 35);
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zh', 'zhong', 'zhongw', 'zhongwen']) await ime.mark(`${a35}${marked}END`, 35 + marked.length);
    await ime.endBeforeEdit('中文字', { next: `${a35}中文字END`, caret: 38, inputType: 'insertFromComposition' });
    expect({ field: field.value, draft: config().title, caret: [field.selectionStart, field.selectionEnd], written: [...new Set(ime.writes)] }).toEqual({
      field: `${a35}中文END`,
      draft: `${a35}中文END`,
      caret: [37, 37],
      written: [`${a35}中文END`],
    });
  });

  // WebKit, Escape: start, input z…zhong, compositionend with nothing (the field still "…zhong"), then
  // the engine takes the marked text out and sends deleteCompositionText.
  it('in WebKit order, a composition given up leaves the draft as it was', async () => {
    const a37 = 'a'.repeat(37);
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a37, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zh', 'zho', 'zhon', 'zhong']) await ime.mark(`${a37}${marked}`);
    await ime.endBeforeEdit('', { next: a37, caret: 37, inputType: 'deleteCompositionText' });
    expect({ field: field.value, draft: config().title, drafts, writes: ime.writes }).toEqual({ field: a37, draft: a37, drafts: [], writes: [] });
  });

  // WebKit, Escape, the engine taking the marked text out without an input: the field is read a task
  // after compositionend.
  it('in WebKit order, a composition given up without an input after it leaves the draft as it was', async () => {
    const a37 = 'a'.repeat(37);
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a37, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zh', 'zho', 'zhon', 'zhong']) await ime.mark(`${a37}${marked}`);
    await ime.endBeforeEdit('', { next: a37, caret: 37, inputType: '', silent: true });
    expect({ field: field.value, draft: config().title, drafts, writes: ime.writes }).toEqual({ field: a37, draft: a37, drafts: [], writes: [] });
  });

  // An engine that sends an input, no longer composing, after compositionend although the last input of
  // the composition already carried the commit: start, input z…中, compositionend 中, input 中.
  it('takes the commit once when an input follows compositionend with the commit already in the field', async () => {
    const a37 = 'a'.repeat(37);
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a37, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zh', 'zho', 'zhon', 'zhong', '中']) await ime.mark(`${a37}${marked}`);
    await ime.endBeforeEdit('中', { next: `${a37}中`, caret: 38, inputType: 'insertFromComposition' });
    expect({ field: field.value, draft: config().title, drafts, writes: ime.writes }).toEqual({
      field: `${a37}中`,
      draft: `${a37}中`,
      drafts: [JSON.stringify({ title: `${a37}中` })],
      writes: [],
    });
  });

  // Korean composes a syllable at a time; the key that cannot join the syllable ends it and starts the
  // next. Chromium: start, input ㅎ…한, compositionend 한, compositionstart, input ㄱ…글, compositionend 글,
  // compositionstart, input ㄴ…날, compositionend 날.
  it('in Chromium order, takes each Korean syllable whole and cuts the one past the limit', async () => {
    const a38 = 'a'.repeat(38);
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a38, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['ㅎ', '하', '한']) await ime.mark(`${a38}${marked}`);
    await ime.endAndStart('한');
    for (const marked of ['ㄱ', '그', '글']) await ime.mark(`${a38}한${marked}`);
    await ime.endAndStart('글');
    for (const marked of ['ㄴ', '나', '날']) await ime.mark(`${a38}한글${marked}`);
    await ime.end('날');
    expect({ field: field.value, draft: config().title, drafts, written: [...new Set(ime.writes)] }).toEqual({
      field: `${a38}한글`,
      draft: `${a38}한글`,
      drafts: [JSON.stringify({ title: `${a38}한` }), JSON.stringify({ title: `${a38}한글` })],
      written: [`${a38}한글`],
    });
  });

  // WebKit: start, input ㅎ…한, compositionend 한, the engine puts 한 in and sends insertFromComposition,
  // compositionstart, input ㄱ…글, the same for 글, then ㄴ…날 and compositionend 날 with its input.
  it('in WebKit order, takes each Korean syllable whole and cuts the one past the limit', async () => {
    const a38 = 'a'.repeat(38);
    const { config, drafts } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a38, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['ㅎ', '하', '한']) await ime.mark(`${a38}${marked}`);
    await ime.endAndStart('한', { next: `${a38}한`, caret: 39 });
    for (const marked of ['ㄱ', '그', '글']) await ime.mark(`${a38}한${marked}`);
    await ime.endAndStart('글', { next: `${a38}한글`, caret: 40 });
    for (const marked of ['ㄴ', '나', '날']) await ime.mark(`${a38}한글${marked}`);
    await ime.endBeforeEdit('날', { next: `${a38}한글날`, caret: 41, inputType: 'insertFromComposition' });
    expect({ field: field.value, draft: config().title, drafts, written: [...new Set(ime.writes)] }).toEqual({
      field: `${a38}한글`,
      draft: `${a38}한글`,
      drafts: [JSON.stringify({ title: `${a38}한` }), JSON.stringify({ title: `${a38}한글` })],
      written: [`${a38}한글`],
    });
  });

  // Focus leaves while composing. Chromium commits first: input 中文字 (composing), compositionend, then
  // blur, in one task; the field is read a task after compositionend, without focus.
  it('in Chromium order, takes the commit when focus leaves during the composition, and shows it cut', async () => {
    const a38 = 'a'.repeat(38);
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a38, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    for (const marked of ['z', 'zhong', '中文字']) await ime.mark(`${a38}${marked}`);
    field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data: '中文字' }));
    field.blur();
    await settle();
    expect({ focused: document.activeElement === field, field: field.value, draft: config().title }).toEqual({ focused: false, field: `${a38}中文`, draft: `${a38}中文` });
  });

  // Chromium: start, input z…zhong in a caption at 138 of 140, input 中, compositionend 中.
  it('counts the draft while composing, so nothing is said of marked text that is not there yet', async () => {
    const a138 = 'a'.repeat(138);
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: a138 } });
    const field = caption();
    field.focus();
    const ime = edited(field);
    const area = field.closest('.text-area');
    const seen = () => ({
      count: area?.querySelector('.counter')?.textContent,
      over: area?.querySelector('.counter')?.classList.contains('over'),
      said: area?.querySelector('[role="status"]')?.textContent,
    });

    await ime.start();
    for (const marked of ['z', 'zh', 'zho', 'zhon', 'zhong']) await ime.mark(`${a138}${marked}`);
    const composing = seen();
    await ime.mark(`${a138}中`);
    await ime.end('中');
    expect({ composing, committed: seen(), draft: config().caption }).toEqual({
      composing: { count: msg('profile.fieldCounter', { count: 138, max: 140 }), over: false, said: '' },
      committed: { count: msg('profile.fieldCounter', { count: 139, max: 140 }), over: false, said: '' },
      draft: `${a138}中`,
    });
  });

  // Chromium: start, input z…zhong in a text at 998 of 1000, and in a title at 38 of 40.
  it('counts the draft of the text and of the title while composing', async () => {
    const { config } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: 'a'.repeat(38), body: 'b'.repeat(998) } });
    const body = screen.getByRole('textbox', { name: msg('profile.textBody') }) as HTMLTextAreaElement;
    body.focus();
    const ime = edited(body);

    await ime.start();
    await ime.mark(`${'b'.repeat(998)}zhong`);
    const bodyCount = body.closest('.text-area')?.querySelector('.counter')?.textContent;
    const field = title();
    field.focus();
    const named = edited(field);
    await named.start();
    await named.mark(`${'a'.repeat(38)}zhong`);
    expect({ bodyCount, titleCount: field.closest('.field')?.querySelector('.counter')?.textContent, draft: config().body }).toEqual({
      bodyCount: msg('profile.fieldCounter', { count: 998, max: 1000 }),
      titleCount: msg('profile.fieldCounter', { count: 38, max: 40 }),
      draft: 'b'.repeat(998),
    });
  });

  // The settings close in the task after compositionend in Chromium's order: nothing is taken once they
  // are gone.
  it('takes nothing once the settings are gone before the commit is read', async () => {
    const a37 = 'a'.repeat(37);
    const { drafts, unmount } = applied({ id: 'b1', type: 'text', width: 'full', config: { title: a37, body: 'B' } });
    const field = title();
    field.focus();
    const ime = edited(field);

    await ime.start();
    await ime.mark(`${a37}中`);
    field.dispatchEvent(new CompositionEvent('compositionend', { bubbles: true, data: '中' }));
    unmount();
    await settle();
    expect(drafts).toEqual([]);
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

  it('of a field without focus is left where the browser put it: the field only shows the draft', async () => {
    const { config } = applied({ id: 'b1', type: 'pinned', width: 'full', config: { igdbId: 21, caption: `${'a'.repeat(130)}END` } });
    const field = caption();
    const keys = edited(field);

    await keys.type(`${'a'.repeat(130)}${'z'.repeat(10)}END`, 140);
    expect({ focused: document.activeElement === field, field: field.value, draft: config().caption, caret: caret(field) }).toEqual({
      focused: false,
      field: `${'a'.repeat(130)}${'z'.repeat(7)}END`,
      draft: `${'a'.repeat(130)}${'z'.repeat(7)}END`,
      caret: [140, 140],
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
