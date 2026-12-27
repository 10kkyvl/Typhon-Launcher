import { screen } from '@testing-library/svelte';
import type { ComponentProps } from 'svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import type { LibraryGame } from '../services/library';
import type { WrapperId, WrapperInfo } from '../services/wrappers';
import { renderDom } from '../testing/dom';
import { resetBindings } from '../testing/fakeBinding';
import { sentToGo } from '../testing/gameDialogsTesting';
import { description, hintOnFocus } from '../testing/hints';
import PropertiesCompat from './PropertiesCompat.svelte';
import PropertiesLaunch from './PropertiesLaunch.svelte';
import PropertiesPlaying from './PropertiesPlaying.svelte';

// The parts of GamePropertiesModal on their own, with the dialog's state passed in by hand: the
// moment a control the player is on turns held. A wrapper switch rewrites the game's files, so the
// parts run on the recording runtime and nothing may reach Go.
vi.mock('@wailsio/runtime', async () => (await import('../testing/gameDialogsTesting')).goRuntime());

afterEach(() => {
  const sent = sentToGo();
  resetBindings();
  document.body.replaceChildren();
  expect(sent).toEqual([]);
});

const RUNNING = 'modals.actionRunning';
const OTHER = 'Wait until the launch file is set';

function launch(patch: Partial<ComponentProps<typeof PropertiesLaunch>> = {}): ComponentProps<typeof PropertiesLaunch> {
  return {
    emulated: false,
    adminShown: true,
    argsLoading: false,
    argsBusy: false,
    argsDirty: false,
    argsLoadError: '',
    argsError: '',
    onsave: vi.fn(),
    admin: false,
    adminBusy: false,
    adminError: '',
    onadmin: vi.fn(),
    ...patch,
  };
}

function playing(patch: Partial<ComponentProps<typeof PropertiesPlaying>> = {}): ComponentProps<typeof PropertiesPlaying> {
  return {
    game: { id: 'g1', title: 'Hades' } as LibraryGame,
    gameModeShown: false,
    gameModeMac: false,
    gameModeError: '',
    gameModeChosen: () => undefined,
    ongamemode: vi.fn(),
    presence: true,
    presenceBusy: false,
    presenceError: '',
    onpresence: vi.fn(),
    ...patch,
  };
}

function compat(patch: Partial<ComponentProps<typeof PropertiesCompat>> = {}): ComponentProps<typeof PropertiesCompat> {
  return {
    compat: { supported: true, arch: 'x86', imports: ['d3d9.dll'], suggested: 'dgvoodoo', active: null, problem: null } as unknown as WrapperInfo,
    loading: false,
    visible: true,
    on: false,
    busy: false,
    heldBy: '',
    running: false,
    locked: false,
    suggested: 'dgvoodoo',
    api: 'Direct3D 9',
    view: null,
    actions: null,
    files: '',
    force: false,
    wrapper: 'dgvoodoo' as WrapperId,
    preset: 'default',
    action: '' as const,
    error: '',
    keepOffer: false,
    onswitch: vi.fn(),
    onforce: vi.fn(),
    onwrapper: vi.fn(),
    onrevert: vi.fn(),
    onkeep: vi.fn(),
    ...patch,
  };
}

// Chromium drops the focus of a control that turns natively disabled; jsdom does not. So "keeps the
// focus" is: the same element still has it and is not disabled.
function keptHeld(control: HTMLElement, reason: string) {
  expect(document.activeElement).toBe(control);
  expect(control).toHaveProperty('disabled', false);
  expect(control.getAttribute('aria-disabled')).toBe('true');
  expect(description(control)).toBe(reason);
}

describe('PropertiesLaunch: the administrator switch while its change runs', () => {
  it('keeps the focus it had, says why once, and refuses a press, Enter and Space itself', async () => {
    const props = launch();
    const { rerender, user } = renderDom(PropertiesLaunch, props);
    const toggle = screen.getByRole('switch', { name: msg('modals.propertiesAdminTitle') });
    toggle.focus();

    await rerender({ ...props, adminBusy: true });
    keptHeld(screen.getByRole('switch', { name: msg('modals.propertiesAdminTitle') }), msg(RUNNING));
    expect(screen.getByRole('switch')).toBe(toggle);

    await user.keyboard('{Enter}');
    await user.keyboard(' ');
    await user.click(toggle);
    expect(props.onadmin).not.toHaveBeenCalled();
    expect(toggle.getAttribute('aria-checked')).toBe('false');
  });

  it('shows why as its hint on keyboard focus', async () => {
    renderDom(PropertiesLaunch, launch({ adminBusy: true }));
    expect(await hintOnFocus(screen.getByRole('switch', { name: msg('modals.propertiesAdminTitle') }))).toBe(msg(RUNNING));
  });
});

describe('PropertiesPlaying: the Discord switch while its change runs', () => {
  it('keeps the focus it had, says why once, and refuses a press, Enter and Space itself', async () => {
    const props = playing();
    const { rerender, user } = renderDom(PropertiesPlaying, props);
    const toggle = screen.getByRole('switch', { name: msg('modals.propertiesPresenceTitle') });
    toggle.focus();

    await rerender({ ...props, presenceBusy: true });
    keptHeld(toggle, msg(RUNNING));
    expect(screen.getByRole('switch')).toBe(toggle);

    await user.keyboard('{Enter}');
    await user.keyboard(' ');
    await user.click(toggle);
    expect(props.onpresence).not.toHaveBeenCalled();
    expect(toggle.getAttribute('aria-checked')).toBe('true');
  });

  it('shows why as its hint on keyboard focus', async () => {
    renderDom(PropertiesPlaying, playing({ presenceBusy: true }));
    expect(await hintOnFocus(screen.getByRole('switch', { name: msg('modals.propertiesPresenceTitle') }))).toBe(msg(RUNNING));
  });
});

describe('PropertiesCompat: the switch and the wrapper choice turning held under the focus', () => {
  const toggleName = () => msg('modals.compatToggle');

  // What holds the section, and the words it is held with.
  const holds: [string, Partial<ComponentProps<typeof PropertiesCompat>>, () => string][] = [
    ['its own change runs', { busy: true }, () => msg(RUNNING)],
    ['another write of the game runs', { heldBy: OTHER }, () => OTHER],
    ['the game starts', { running: true }, () => msg('modals.compatRunning')],
  ];

  it.each(holds)('the switch keeps the focus when %s, says why once, and refuses a press', async (_when, patch, reason) => {
    const props = compat();
    const { rerender, user } = renderDom(PropertiesCompat, props);
    const toggle = screen.getByRole('switch', { name: toggleName() });
    toggle.focus();

    await rerender({ ...props, ...patch });
    keptHeld(toggle, reason());
    expect(screen.getByRole('switch')).toBe(toggle);

    await user.keyboard('{Enter}');
    await user.click(toggle);
    expect(props.onswitch).not.toHaveBeenCalled();
  });

  it.each([
    ['wrapper', () => msg('modals.compatWrapper')],
    ['preset', () => msg('modals.compatPresetLabel')],
  ] as const)('the %s choice keeps the focus when it turns held, says why, and opens no list', async (_name, label) => {
    for (const [, patch, reason] of holds) {
      const props = compat();
      const { rerender, user, unmount } = renderDom(PropertiesCompat, props);
      const field = screen.getByRole('combobox', { name: label() });
      field.focus();

      await rerender({ ...props, ...patch });
      keptHeld(field, reason());

      await user.keyboard('{Enter}');
      await user.keyboard('{ArrowDown}');
      await user.click(field);
      expect(screen.queryByRole('listbox')).toBeNull();
      expect(props.onwrapper).not.toHaveBeenCalled();
      unmount();
    }
  });

  it('a switch locked with nothing to wrap stays natively disabled, as before', () => {
    renderDom(PropertiesCompat, compat({ locked: true, suggested: '' }));
    const toggle = screen.getByRole('switch', { name: toggleName() });
    expect(toggle).toHaveProperty('disabled', true);
    expect(toggle.hasAttribute('aria-disabled')).toBe(false);
  });
});

describe('PropertiesCompat: a switch with nothing to wrap, while a write or the game holds the dialog', () => {
  it.each([
    ['another write of the game', { heldBy: 'Wait until the launch file is set' }],
    ['the game running', { running: true }],
  ] as const)('held by %s it stays out of reach and says nothing, so it never turns disabled under a focus', async (_what, patch) => {
    const props = compat({ locked: true, suggested: '', ...patch });
    const { rerender } = renderDom(PropertiesCompat, props);
    const toggle = screen.getByRole('switch', { name: msg('modals.compatToggle') }) as HTMLButtonElement;

    expect([toggle.disabled, toggle.getAttribute('aria-disabled'), description(toggle)]).toEqual([true, null, '']);

    await rerender({ ...props, heldBy: '', running: false });
    expect(toggle.disabled).toBe(true);
  });
});

describe('PropertiesCompat: the wrapper’s progress', () => {
  it('with the amount unknown, the bar says what runs and claims no number', () => {
    const text = msg('modals.compatExtractingUnknown');
    renderDom(PropertiesCompat, compat({ busy: true, view: { text, fraction: null } }));
    const bar = screen.getByRole('progressbar', { name: msg('modals.compatTitle') });
    expect(bar.getAttribute('aria-busy')).toBe('true');
    expect(bar.hasAttribute('aria-valuenow')).toBe(false);
    expect(bar.getAttribute('aria-valuetext')).toBe(text);
  });
});
