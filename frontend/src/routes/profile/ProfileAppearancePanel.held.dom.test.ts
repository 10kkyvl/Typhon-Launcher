import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../../bindings/typhon/internal/account', async (original) => (await import('./profileTesting')).fakeService(await original(), 'account'));
vi.mock('../../../bindings/typhon/internal/profile', async (original) => (await import('./profileTesting')).fakeService(await original(), 'profile'));
vi.mock('../../../bindings/typhon/internal/messaging', async (original) => (await import('./profileTesting')).fakeService(await original(), 'messaging'));
vi.mock('../../lib/services/account', async (original) => (await import('./profileTesting')).accountService(await original()));
vi.mock('../../lib/services/profile', async (original) => (await import('./profileTesting')).profileService(await original()));
vi.mock('../../lib/services/profileCover', async (original) => (await import('./profileTesting')).coverService(await original()));
vi.mock('../../lib/stores/messaging', async (original) => (await import('./profileTesting')).messagingStore(await original()));

import { get } from 'svelte/store';
import { locale, msg } from '../../lib/i18n';
import { CUSTOM_THEME, DEFAULT_APPEARANCE } from '../../lib/profile/appearance';
import { STATUS_EMOJI } from '../../lib/profile/appearanceEmoji';
import { DEFAULT_PROFILE, updateProfile, type CurrentUser, type ProfileAppearance, type ProfileSettings } from '../../lib/services/account';
import { EMPTY_SNAPSHOT, getProfilePreview, getProfileSnapshot } from '../../lib/services/profile';
import { uploadProfileCover } from '../../lib/services/profileCover';
import { profileDraft, profileSnapshot } from '../../lib/stores/profile';
import { navigate, resetHistory, stayHere } from '../../lib/stores/router';
import { toasts } from '../../lib/stores/toasts';
import { authState, currentUser, savingProfile } from '../../lib/stores/user';
import { renderDom } from '../../lib/testing/dom';
import { calls, resetBindings } from '../../lib/testing/fakeBinding';
import { description, hintOnFocus } from '../../lib/testing/hints';
import Profile from './Profile.svelte';
import Panel from './ProfileAppearancePanel.svelte';
import { player, SNAPSHOT } from './profileFixtures';
import { pending } from './profileTesting';

// The appearance panel while it is held: the profile saves (Profile passes `disabled`), or the cover is
// read, uploaded or cropped. Every control stays where the player can reach it and says why once; a
// press or a key on it changes nothing in the draft; once the hold ends it works again. jsdom keeps
// the focus of a control that turns disabled (Chromium drops it to <body>), so the tests read the
// attributes that decide it.

// jsdom decodes no picture: this one says it loaded, at a size the panel takes.
class LoadedImage {
  naturalWidth = 1600;
  naturalHeight = 400;
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  set src(_url: string) {
    queueMicrotask(() => this.onload?.());
  }
}

const me: CurrentUser = player();
const SAVING = () => msg('social.saving');
const RUNNING = () => msg('modals.actionRunning');

// A draft that shows every control the panel has: the custom gradient (both colours, the angle, the
// pure switch), a name and a frame colour of its own (their "same as accent"), an emoji and a status.
function look(extra: Partial<ProfileAppearance> = {}): ProfileSettings {
  return {
    ...DEFAULT_PROFILE,
    statusEmoji: STATUS_EMOJI[0],
    statusText: 'Back soon',
    appearance: { ...DEFAULT_APPEARANCE, theme: CUSTOM_THEME, parallax: false, nameColor: '#112233', frameColor: '#445566', ...extra },
  };
}

function mount(draft: ProfileSettings, disabled = false) {
  authState.set('authenticated');
  currentUser.set(me);
  const view = renderDom(Panel, { draft, disabled });
  const panel = view.container.querySelector<HTMLElement>('.panel') as HTMLElement;
  return { ...view, panel };
}

// The control's name for a failure line: its label, the text its label ids point to, or its text.
function named(control: HTMLElement): string {
  const labelled = (control.getAttribute('aria-labelledby') ?? '')
    .split(/\s+/)
    .map((id) => document.getElementById(id)?.textContent?.trim() ?? '')
    .join(' ')
    .trim();
  return control.getAttribute('aria-label') || labelled || control.textContent?.trim() || control.tagName;
}
const status = () => screen.getByRole('textbox', { name: msg('profileStyle.status') });
const group = (name: string) => screen.getByRole('radiogroup', { name });
const unchecked = (radios: HTMLElement) => within(radios).getAllByRole('radio').find((radio) => radio.getAttribute('aria-checked') !== 'true') as HTMLElement;
const checked = (radios: HTMLElement) => within(radios).getAllByRole('radio').find((radio) => radio.getAttribute('aria-checked') === 'true') as HTMLElement;

// Every control of the panel the player can reach, but the status field (held read-only) and the
// hidden file input the player never reaches.
function controls(panel: HTMLElement): HTMLElement[] {
  return [...panel.querySelectorAll<HTMLElement>('button, input:not([type="file"]), [role="slider"]')].filter((control) => control !== status());
}

// How each control is held: what is wrong with it, one line each; empty when every one is focusable,
// aria-disabled and says `why` once (a radio through its group, never through itself as well). A
// control busy with its own action says nothing more.
function unheld(panel: HTMLElement, why: string): string[] {
  return controls(panel).flatMap((control) => {
    const radio = control.getAttribute('role') === 'radio';
    const owner = control.closest<HTMLElement>('[role="radiogroup"]');
    const out: string[] = [];
    if (control.matches(':disabled')) out.push('natively disabled');
    if (control.getAttribute('aria-disabled') !== 'true') out.push('not aria-disabled');
    if (control.getAttribute('aria-busy') !== 'true') {
      // After its own description, if it has one (a switch's hint), and once.
      const said = radio && owner ? description(owner) : description(control);
      if (!said.endsWith(why) || said.split(why).length !== 2) out.push(`says "${said}"`);
      if (radio && description(control).includes(why)) out.push('says it twice');
    }
    return out.map((what) => `${named(control)}: ${what}`);
  });
}

// A press and the keys on every kind of control of the panel.
async function pressEverything(user: ReturnType<typeof mount>['user']) {
  for (const name of [msg('profile.theme'), msg('profileStyle.accentOwn'), msg('profileStyle.frame'), msg('profileStyle.nameStyle'), msg('profileStyle.emojiPick')]) {
    const radios = group(name);
    await user.click(unchecked(radios));
    checked(radios).focus();
    await user.keyboard('{ArrowRight}{End}{Enter} ');
  }
  const accentSource = group(msg('profile.accent'));
  await user.click(unchecked(accentSource));
  checked(accentSource).focus();
  await user.keyboard('{ArrowRight}');
  const pure = screen.getByRole('switch', { name: msg('profileStyle.customPure') });
  await user.click(pure);
  pure.focus();
  await user.keyboard(' ');
  for (const name of [msg('profileStyle.angle'), msg('profile.dim')]) {
    screen.getByRole('slider', { name }).focus();
    await user.keyboard('{ArrowRight}{End}');
  }
  screen.getByRole('slider', { name: msg('settings.accentShade') }).focus();
  await user.keyboard('{ArrowRight}{ArrowUp}');
  await fireEvent.input(screen.getByRole('slider', { name: msg('settings.accentHue') }), { target: { value: '200' } });
  const hex = screen.getByRole('textbox', { name: `${msg('profileStyle.colorFrom')} HEX` });
  await user.type(hex, '445566');
  await user.click(screen.getByRole('button', { name: msg('profileStyle.colorTo') }));
  await user.click(screen.getByRole('button', { name: msg('profileStyle.singleColor') }));
  await user.click(screen.getByRole('button', { name: msg('settings.accentCustom') }));
  for (const same of screen.getAllByRole('button', { name: msg('profileStyle.colorAsAccent') })) await user.click(same);
  await user.click(screen.getByRole('button', { name: msg('profileStyle.emojiPick') }));
  await user.click(screen.getByRole('button', { name: msg('profileStyle.emojiClear') }));
  await user.click(screen.getByRole('button', { name: msg('profile.reset') }));
  await user.type(status(), ' and away');
}

beforeEach(() => {
  locale.set('en');
  resetBindings();
  vi.stubGlobal('Image', LoadedImage);
});

afterEach(() => {
  cleanup();
  expect(calls).toEqual([]);
  for (const mock of [getProfileSnapshot, getProfilePreview, updateProfile, uploadProfileCover]) vi.mocked(mock).mockReset();
  vi.unstubAllGlobals();
  stayHere();
  resetHistory();
  currentUser.set(null);
  authState.set('bootstrapping');
  savingProfile.set(false);
  profileSnapshot.set(EMPTY_SNAPSHOT);
  profileDraft.set(null);
  toasts.set([]);
  document.body.replaceChildren();
});

describe('the appearance panel while the profile saves', () => {
  it('keeps every control focusable, aria-disabled and described by the saving words, once', async () => {
    const draft = look();
    const { user, panel, rerender } = mount(draft);
    // The palette and the emoji grid were open when the save began.
    await user.click(screen.getByRole('button', { name: msg('profileStyle.colorFrom') }));
    await user.click(screen.getByRole('button', { name: msg('profileStyle.emojiPick') }));

    await rerender({ draft, disabled: true });

    expect(controls(panel).length).toBeGreaterThan(40);
    expect(unheld(panel, SAVING())).toEqual([]);
    expect({ readonly: (status() as HTMLInputElement).readOnly, disabled: status().matches(':disabled'), reason: description(status()) }).toEqual({
      readonly: true,
      disabled: false,
      reason: SAVING(),
    });
  });

  it('a press or a key on each kind of control changes nothing in the draft and opens nothing', async () => {
    const draft = look();
    const { user, rerender } = mount(draft);
    await user.click(screen.getByRole('button', { name: msg('profileStyle.colorFrom') }));
    await user.click(screen.getByRole('button', { name: msg('profileStyle.emojiPick') }));
    await rerender({ draft, disabled: true });
    const before = structuredClone(draft);

    await pressEverything(user);

    expect(draft).toEqual(before);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(get(toasts)).toEqual([]);
    expect(screen.getByRole('button', { name: msg('profileStyle.emojiPick') }).getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByRole('button', { name: msg('profileStyle.colorTo') }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByRole('button', { name: msg('settings.accentCustom') }).getAttribute('aria-expanded')).toBe('false');
  });

  it('a radio tile that holds focus when the hold begins keeps it, and the arrows move nothing', async () => {
    const draft = look();
    const { user, rerender } = mount(draft);
    const themes = group(msg('profile.theme'));
    const tile = checked(themes);
    tile.focus();

    await rerender({ draft, disabled: true });
    await user.keyboard('{ArrowRight}');

    expect({ focused: document.activeElement === tile, disabled: tile.matches(':disabled'), checked: checked(themes) }).toEqual({ focused: true, disabled: false, checked: tile });
  });

  it('once the save is over, every kind of control works again', async () => {
    const draft = look();
    const { user, panel, rerender } = mount(draft, true);

    await rerender({ draft, disabled: false });

    expect(controls(panel).filter((control) => control.matches(':disabled') || control.getAttribute('aria-disabled') === 'true').map(named)).toEqual([]);
    expect(description(group(msg('profile.theme')))).toBe('');
    await user.click(unchecked(group(msg('profile.theme'))));
    expect(draft.appearance?.theme).not.toBe(CUSTOM_THEME);
    await user.type(status(), '!');
    expect(draft.statusText).toBe('Back soon!');
  });
});

// The plain radios, swatches and colour toggles show the reason as their hint, as the kit's held radio
// group does, and are not described by it a second time: a radio hears it through its group.
describe('the appearance panel shows why a plain held control refuses', () => {
  async function plainOfEachKind(user: ReturnType<typeof mount>['user']) {
    await user.click(screen.getByRole('button', { name: msg('profileStyle.emojiPick') }));
    (document.activeElement as HTMLElement | null)?.blur();
    return [
      checked(group(msg('profile.theme'))),
      screen.getByRole('button', { name: msg('profileStyle.colorTo') }),
      checked(group(msg('profileStyle.accentOwn'))),
      checked(group(msg('profileStyle.frame'))),
      checked(group(msg('profileStyle.nameStyle'))),
      checked(group(msg('profileStyle.emojiPick'))),
    ];
  }

  it('held, a radio tile, a swatch, a frame and a name card, an emoji cell and a colour toggle each show the reason on focus, heard once', async () => {
    const draft = look();
    const { user, rerender } = mount(draft);
    const cells = await plainOfEachKind(user);
    await rerender({ draft, disabled: true });

    const seen = [];
    for (const cell of cells) {
      const owner = cell.closest<HTMLElement>('[role="radiogroup"]');
      seen.push({ name: named(cell), hint: await hintOnFocus(cell), own: description(cell).split(SAVING()).length - 1, group: owner ? description(owner) : null });
    }
    expect(seen).toEqual(
      cells.map((cell) => {
        const radio = cell.getAttribute('role') === 'radio';
        return { name: named(cell), hint: SAVING(), own: radio ? 0 : 1, group: radio ? SAVING() : null };
      }),
    );
  });

  it('not held, the same controls show no hint of a reason', async () => {
    const draft = look();
    const { user } = mount(draft);
    const cells = await plainOfEachKind(user);

    const hints = [];
    for (const cell of cells) hints.push(await hintOnFocus(cell));
    expect(hints).toEqual(cells.map(() => null));
  });
});

describe('the appearance panel while a cover uploads', () => {
  it('holds every other control with the action-running words; the hold ends with the answer', async () => {
    const answer = pending<string>();
    vi.mocked(uploadProfileCover).mockReturnValueOnce(answer.promise);
    const draft = look();
    const { user, panel } = mount(draft);
    await user.click(screen.getByRole('button', { name: msg('profileStyle.colorFrom') }));
    await user.click(screen.getByRole('button', { name: msg('profileStyle.emojiPick') }));
    const input =panel.querySelector<HTMLInputElement>('input[type="file"]') as HTMLInputElement;
    Object.defineProperty(input, 'files', { value: [new File(['gif'], 'a.gif', { type: 'image/gif' })], configurable: true });
    input.dispatchEvent(new Event('change', { bubbles: true }));
    await waitFor(() => expect(uploadProfileCover).toHaveBeenCalledOnce());

    expect(unheld(panel, RUNNING())).toEqual([]);
    expect(description(status())).toBe(RUNNING());
    const before = structuredClone(draft);
    await pressEverything(user);
    expect(draft).toEqual(before);

    answer.resolve('https://cdn.example/cover.gif');
    await waitFor(() => expect(draft.appearance?.coverUrl).toBe('https://cdn.example/cover.gif'));
    await waitFor(() => expect(controls(panel).filter((control) => control.getAttribute('aria-disabled') === 'true').map(named)).toEqual([]));
    await user.click(unchecked(group(msg('profile.theme'))));
    expect(draft.appearance?.theme).not.toBe(CUSTOM_THEME);
  });
});

describe('the profile page holds its appearance panel while it saves', () => {
  it('a theme tile holding focus while Save is pressed keeps it, held with the saving words', async () => {
    const answer = pending<CurrentUser>();
    vi.mocked(updateProfile).mockReturnValue(answer.promise);
    vi.mocked(getProfileSnapshot).mockResolvedValue(SNAPSHOT);
    vi.mocked(getProfilePreview).mockResolvedValue(SNAPSHOT);
    navigate('profile');
    const still = player({ appearance: { parallax: false } as ProfileAppearance });
    authState.set('authenticated');
    currentUser.set(still);
    const { user } = renderDom(Profile);
    await user.click(await screen.findByRole('button', { name: msg('profileStyle.edit') }));
    const themes = group(msg('profile.theme'));
    await user.click(unchecked(themes));
    const tile = checked(themes);
    tile.focus();

    await fireEvent.click(screen.getByRole('button', { name: msg('common.save') }));

    await waitFor(() => expect(tile.getAttribute('aria-disabled')).toBe('true'));
    expect({ focused: document.activeElement === tile, disabled: tile.matches(':disabled'), reason: description(themes) }).toEqual({ focused: true, disabled: false, reason: SAVING() });
    await user.keyboard('{ArrowRight}');
    expect(checked(themes)).toBe(tile);

    answer.resolve(still);
    await waitFor(() => expect(screen.queryByRole('button', { name: msg('common.save') })).toBeNull());
  });
});
