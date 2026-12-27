import { screen, waitFor, within } from '@testing-library/svelte';
import { get, writable } from 'svelte/store';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@wailsio/runtime', async () => (await import('../../lib/testing/dom')).wailsRuntime());
vi.mock('../../lib/services/backend', () => ({ inWails: false }));
vi.mock('../../lib/services/settings', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/settings')>()),
  saveSettingsPatch: vi.fn(),
}));
vi.mock('../../lib/services/theme', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/services/theme')>()),
  saveTheme: vi.fn(),
  deleteTheme: vi.fn(),
  selectThemeFile: vi.fn(),
  selectExportPath: vi.fn(),
}));
// The real store applies a theme through the backend; here choosing one only records the choice.
vi.mock('../../lib/stores/theme', async (importOriginal) => {
  const original = await importOriginal<typeof import('../../lib/stores/theme')>();
  return {
    ...original,
    selectTheme: vi.fn(async (id: string) => {
      original.themeMode.set(id === 'system' ? 'system' : 'theme');
      const picked = (await import('svelte/store')).get(original.themeList).find((theme) => theme.id === id);
      if (picked) original.activeTheme.set(picked);
    }),
  };
});

import { msg } from '../../lib/i18n';
import { saveSettingsPatch, type Settings as SettingsData } from '../../lib/services/settings';
import { deleteTheme, saveTheme, selectExportPath, selectThemeFile, type Theme } from '../../lib/services/theme';
import { settings } from '../../lib/stores/settings';
import { activeTheme, selectTheme, themeList, themeMode, themeTrial } from '../../lib/stores/theme';
import { COVER_SCALE, coverSize, density, DENSITY_FACTORS, initViewChoices } from '../../lib/stores/ui';
import { accentPresets } from '../../lib/theme/accent';
import { renderDom } from '../../lib/testing/dom';
import { description, tabbable } from '../../lib/testing/hints';
import AccentPicker from './AccentPicker.svelte';
import AppearanceTab from './AppearanceTab.svelte';

const theme = (id: string, name: string, builtIn: boolean): Theme => ({
  id,
  name,
  base: 'dark',
  tokens: { '--bg': '#101010', '--accent': '#4F6BFF' },
  builtIn,
  updatedAt: '',
});
const DARK = theme('dark', 'Dark', true);
const MINE = theme('mine', 'Mine', false);

beforeEach(() => {
  settings.set({ accentColor: '', tintLogo: false } as SettingsData);
  vi.mocked(saveSettingsPatch).mockImplementation(async (patch) => ({ ...get(settings), ...patch }) as SettingsData);
  themeList.set([DARK, MINE]);
  activeTheme.set(DARK);
  themeMode.set('theme');
});

afterEach(() => {
  document.body.replaceChildren();
  settings.set(null);
  themeList.set([]);
  activeTheme.set(null);
  themeTrial.set(null);
  vi.mocked(saveSettingsPatch).mockReset();
  vi.mocked(selectTheme).mockClear();
  vi.mocked(saveTheme).mockReset();
  vi.mocked(deleteTheme).mockReset();
  vi.mocked(selectThemeFile).mockReset();
  vi.mocked(selectExportPath).mockReset();
});

describe('AccentPicker: the swatches', () => {
  it('marks the theme colour with a check even when the picker has no focus', async () => {
    const { user } = renderDom(AccentPicker, {});
    const theme = screen.getByRole('radio', { name: msg('settings.accentTheme') });
    expect(theme.querySelector('svg')).toBeTruthy();
    await user.click(screen.getByRole('radio', { name: msg('settings.accentPreset1') }));
    await waitFor(() => expect(theme.querySelector('svg')).toBeNull());
    await user.click(theme);
    await waitFor(() => expect(theme.querySelector('svg')).toBeTruthy());
    expect(vi.mocked(saveSettingsPatch)).toHaveBeenLastCalledWith({ accentColor: '' });
  });

  it('are one radio group: Tab reaches the chosen swatch, an arrow chooses the next', async () => {
    const { user } = renderDom(AccentPicker, {});
    const group = screen.getByRole('radiogroup', { name: msg('settings.accentTitle') });
    const radios = within(group).getAllByRole('radio');
    expect(radios.map((radio) => radio.getAttribute('aria-checked'))).toEqual(['true', ...accentPresets.map(() => 'false'), 'false']);
    expect(radios.map((radio) => radio.tabIndex)).toEqual([0, ...accentPresets.map(() => -1), -1]);
    const first = within(group).getByRole('radio', { name: msg('settings.accentPreset1') });

    radios[0].focus();
    await user.keyboard('{ArrowRight}');

    expect(document.activeElement).toBe(first);
    expect(vi.mocked(saveSettingsPatch)).toHaveBeenCalledWith({ accentColor: accentPresets[0] });
    await waitFor(() => expect(first.getAttribute('aria-checked')).toBe('true'));
    expect(first.tabIndex).toBe(0);
    expect(radios[0].getAttribute('aria-checked')).toBe('false');
  });

  // While the choice is saved the swatches refuse presses, but the focused one keeps focus.
  it('keeps focus on the swatch while its choice is saved', async () => {
    let finish: (value: SettingsData) => void = () => {};
    vi.mocked(saveSettingsPatch).mockImplementation(() => new Promise((resolve) => (finish = resolve)));
    const { user } = renderDom(AccentPicker, {});
    const second = screen.getByRole('radio', { name: msg('settings.accentPreset2') });

    await user.click(second);

    expect(document.activeElement).toBe(second);
    expect(second.getAttribute('aria-disabled')).toBe('true');
    await user.keyboard('{ArrowRight}');
    expect(vi.mocked(saveSettingsPatch)).toHaveBeenCalledTimes(1);
    finish({ accentColor: accentPresets[1] } as SettingsData);
    await waitFor(() => expect(second.hasAttribute('aria-disabled')).toBe(false));
    expect(document.activeElement).toBe(second);
  });
});

describe('AccentPicker: a control that cannot act now', () => {
  it('holds Done while the colour is incomplete and the logo tint while a colour is chosen, and says why', async () => {
    const { user } = renderDom(AccentPicker, {});
    await user.click(screen.getByRole('radio', { name: msg('settings.accentCustom') }));
    const field = screen.getByRole('textbox', { name: `${msg('settings.accentTitle')} HEX` });
    await user.clear(field);
    await user.type(field, '#12');
    const done = screen.getByRole('button', { name: msg('settings.accentDone') });
    const tint = screen.getByRole('switch');

    for (const [control, reason] of [[done, msg('settings.accentInvalid')], [tint, msg('settings.accentTintWhileEditing')]] as const) {
      expect(tabbable(control)).toBe(true);
      expect(control.getAttribute('aria-disabled')).toBe('true');
      expect(description(control)).toContain(reason);
      control.focus();
      await user.keyboard('{Enter}');
      await user.click(control);
    }

    expect(vi.mocked(saveSettingsPatch)).not.toHaveBeenCalled();
  });
});

describe('AppearanceTab: a button that cannot act now', () => {
  const held = (button: HTMLElement, reason: string) => {
    expect(tabbable(button)).toBe(true);
    expect(button.getAttribute('aria-disabled')).toBe('true');
    expect(description(button)).toBe(reason);
  };

  it('holds Reset with nothing unsaved and Export with unsaved edits, and says why', async () => {
    const { user } = renderDom(AppearanceTab, {});
    const row = screen.getByText(msg('settings.themeUnsavedRevert')).closest('.row') as HTMLElement;
    const reset = within(row).getByRole('button', { name: msg('settings.themeRevertButton') });
    held(reset, msg('settings.themeRevertNothing'));
    reset.focus();
    await user.keyboard('{Enter}');

    const name = screen.getByRole('textbox', { name: msg('settings.appearanceNameFieldLabel') }) as HTMLInputElement;
    await user.click(name);
    await user.keyboard('X');
    const exportButton = screen.getByRole('button', { name: msg('settings.appearanceExportButton') });
    held(exportButton, msg('settings.appearanceExportDirtyHint'));
    exportButton.focus();
    await user.keyboard('{Enter}');
    await user.click(exportButton);

    expect(name.value).toBe('DarkX');
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('AppearanceTab: a button whose own action runs', () => {
  const state = (button: HTMLButtonElement) => [button.disabled, button.getAttribute('aria-busy'), document.activeElement === button];
  const never = () => new Promise<never>(() => {});

  async function pressTwice(user: ReturnType<typeof renderDom>['user'], button: HTMLButtonElement) {
    button.focus();
    await user.keyboard('{Enter}');
    await user.keyboard('{Enter}');
    await user.click(button);
  }

  it('keeps Import, Save and Export in focus and busy while each runs, and runs each once', async () => {
    activeTheme.set(MINE);
    vi.mocked(selectThemeFile).mockImplementation(never);
    vi.mocked(saveTheme).mockImplementation(never);
    vi.mocked(selectExportPath).mockImplementation(never);
    const { user } = renderDom(AppearanceTab, {});
    const named = (name: string) => screen.getByRole('button', { name }) as HTMLButtonElement;
    const importButton = named(msg('settings.appearanceImportButton'));
    const save = named(msg('common.save'));
    const exportButton = named(msg('settings.appearanceExportButton'));

    for (const [button, call] of [
      [importButton, selectThemeFile],
      [save, saveTheme],
      [exportButton, selectExportPath],
    ] as const) {
      await pressTwice(user, button);
      expect(state(button)).toEqual([false, 'true', true]);
      expect(call).toHaveBeenCalledTimes(1);
    }
  });

  it('keeps Delete on screen and busy while the theme is deleted', async () => {
    activeTheme.set(MINE);
    vi.mocked(deleteTheme).mockImplementation(never);
    const { user } = renderDom(AppearanceTab, {});
    const remove = screen.getByRole('button', { name: msg('common.delete') }) as HTMLButtonElement;
    await user.click(remove);
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: msg('common.delete') }));

    await waitFor(() => expect(deleteTheme).toHaveBeenCalledOnce());
    expect([remove.disabled, remove.getAttribute('aria-busy')]).toEqual([false, 'true']);
  });
});

describe('AppearanceTab', () => {
  async function editName(user: ReturnType<typeof renderDom>['user']) {
    const name = screen.getByRole('textbox', { name: msg('settings.appearanceNameFieldLabel') }) as HTMLInputElement;
    await user.click(name);
    await user.keyboard('X');
    return name;
  }

  it('asks before an arrow drops unsaved edits, and Stay keeps the edits, the choice and focus', async () => {
    const { user } = renderDom(AppearanceTab, {});
    const name = await editName(user);
    const radios = within(screen.getByRole('radiogroup', { name: msg('settings.appearanceTab') })).getAllByRole('radio');
    radios[1].focus();

    await user.keyboard('{ArrowRight}');

    const dialog = await screen.findByRole('dialog', { name: msg('settings.themeDiscardTitle') });
    expect(vi.mocked(selectTheme)).not.toHaveBeenCalled();
    await user.click(within(dialog).getByRole('button', { name: msg('settings.themeDiscardStay') }));

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(vi.mocked(selectTheme)).not.toHaveBeenCalled();
    expect(radios[1].getAttribute('aria-checked')).toBe('true');
    expect(document.activeElement).toBe(radios[1]);
    expect(name.value).toBe('DarkX');
  });

  it('chooses the tile once the edits are given up', async () => {
    const { user } = renderDom(AppearanceTab, {});
    await editName(user);
    const radios = within(screen.getByRole('radiogroup', { name: msg('settings.appearanceTab') })).getAllByRole('radio');

    await user.click(radios[2]);
    const dialog = await screen.findByRole('dialog', { name: msg('settings.themeDiscardTitle') });
    expect(dialog.textContent).toContain(msg('settings.themeDiscardText', { name: 'DarkX' }));
    await user.click(within(dialog).getByRole('button', { name: msg('settings.themeCustomRevert') }));

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(vi.mocked(selectTheme)).toHaveBeenCalledWith('mine');
    await waitFor(() => expect(radios[2].getAttribute('aria-checked')).toBe('true'));
    expect((screen.getByRole('textbox', { name: msg('settings.appearanceNameFieldLabel') }) as HTMLInputElement).value).toBe('Mine');
  });

  // From the keyboard the dialog was opened from the tile left behind, which is where it would give
  // focus back: the chosen tile has to take it.
  it('puts focus on the tile an arrow chose once the edits are given up', async () => {
    const { user } = renderDom(AppearanceTab, {});
    await editName(user);
    const radios = within(screen.getByRole('radiogroup', { name: msg('settings.appearanceTab') })).getAllByRole('radio');
    radios[1].focus();

    await user.keyboard('{ArrowRight}');
    const dialog = await screen.findByRole('dialog', { name: msg('settings.themeDiscardTitle') });
    within(dialog).getByRole('button', { name: msg('settings.themeCustomRevert') }).focus();
    await user.keyboard('{Enter}');

    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await waitFor(() => expect(radios[2].getAttribute('aria-checked')).toBe('true'));
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(document.activeElement).toBe(radios[2]);
  });

  // A kept trial checks the draft at every edit: its errors stay up to date on screen but are not
  // announced while the user types; pressing Try or Save is what announces them.
  it('keeps the errors of a kept trial quiet while typing and announces them on Try', async () => {
    themeTrial.set({ name: 'Dark', endsAt: 0, kept: true });
    const { user } = renderDom(AppearanceTab, {});
    await user.click(screen.getByRole('button', { name: msg('settings.appearanceShowAdvanced') }));
    await user.click(screen.getByRole('textbox', { name: msg('settings.appearanceCustomCssLabel') }));
    await user.paste('.a {');

    const quiet = await waitFor(() => {
      const item = document.querySelector<HTMLElement>('.errors li');
      expect(item?.textContent).toBeTruthy();
      return item as HTMLElement;
    });
    expect(quiet.closest('[data-tone]')?.getAttribute('data-tone')).toBe('danger');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.queryByRole('status')).toBeNull();

    await user.click(screen.getByRole('button', { name: msg('settings.themeTry') }));

    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain(quiet.textContent ?? '');
  });

  it('shows the custom CSS through a disclosure that says it is expanded', async () => {
    const { user } = renderDom(AppearanceTab, {});
    const toggle = screen.getByRole('button', { name: msg('settings.appearanceShowAdvanced') });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(toggle.hasAttribute('aria-pressed')).toBe(false);
    const region = document.getElementById(toggle.getAttribute('aria-controls') ?? '');
    expect(region).not.toBeNull();

    toggle.focus();
    await user.keyboard('{Enter}');

    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(toggle.textContent?.trim()).toBe(msg('settings.appearanceHideAdvanced'));
    expect(within(region as HTMLElement).getByRole('textbox')).toBeTruthy();
  });

  it('reports a refused save in an alert', async () => {
    const { user } = renderDom(AppearanceTab, {});
    await user.click(screen.getByRole('button', { name: msg('settings.appearanceShowAdvanced') }));
    const css = screen.getByRole('textbox', { name: msg('settings.appearanceCustomCssLabel') });
    await user.click(css);
    await user.paste('@import "x";');

    await user.click(screen.getByRole('button', { name: msg('common.save') }));

    const alert = await screen.findByRole('alert');
    expect(alert.textContent?.trim()).not.toBe('');
    expect(vi.mocked(saveTheme)).not.toHaveBeenCalled();
  });
});

describe('AppearanceTab: the cover size and the density', () => {
  // As main.ts starts them before the first paint.
  let stopViewChoices = () => {};
  beforeEach(() => {
    stopViewChoices = initViewChoices(writable(false));
  });
  afterEach(() => {
    coverSize.set('medium');
    density.set('comfortable');
    stopViewChoices();
  });

  const group = (label: 'settings.appearanceCoverSizeLabel' | 'settings.appearanceDensityLabel') => screen.getByRole('radiogroup', { name: msg(label) });
  const checked = (radios: HTMLElement) =>
    within(radios)
      .getAllByRole('radio')
      .filter((radio) => radio.getAttribute('aria-checked') === 'true')
      .map((radio) => radio.textContent?.trim());
  const options = (radios: HTMLElement) => within(radios).getAllByRole('radio').map((radio) => radio.textContent?.trim());

  it('are two rows of choices named by their labels, showing what this device holds', () => {
    coverSize.set('large');
    renderDom(AppearanceTab, {});

    const covers = group('settings.appearanceCoverSizeLabel');
    expect(options(covers)).toEqual(
      [msg('settings.appearanceCoverSizeSmall'), msg('settings.appearanceCoverSizeMedium'), msg('settings.appearanceCoverSizeLarge')],
    );
    expect(checked(covers)).toEqual([msg('settings.appearanceCoverSizeLarge')]);
    const dense = group('settings.appearanceDensityLabel');
    expect(options(dense)).toEqual([msg('settings.appearanceDensityComfortable'), msg('settings.appearanceDensityCompact')]);
    expect(checked(dense)).toEqual([msg('settings.appearanceDensityComfortable')]);
  });

  it('apply a choice at once, by a press and by the arrow keys, and save nothing to the settings file', async () => {
    const { user } = renderDom(AppearanceTab, {});

    await user.click(within(group('settings.appearanceCoverSizeLabel')).getByRole('radio', { name: msg('settings.appearanceCoverSizeSmall') }));
    expect(get(coverSize)).toBe('small');
    expect(document.documentElement.style.getPropertyValue('--cover-scale')).toBe(String(COVER_SCALE.small));
    expect(checked(group('settings.appearanceCoverSizeLabel'))).toEqual([msg('settings.appearanceCoverSizeSmall')]);

    within(group('settings.appearanceDensityLabel')).getByRole('radio', { name: msg('settings.appearanceDensityComfortable') }).focus();
    await user.keyboard('{ArrowRight}');
    expect(get(density)).toBe('compact');
    expect(document.documentElement.style.getPropertyValue('--density-space')).toBe(String(DENSITY_FACTORS.compact.space));
    expect(checked(group('settings.appearanceDensityLabel'))).toEqual([msg('settings.appearanceDensityCompact')]);
    expect(saveSettingsPatch).not.toHaveBeenCalled();
  });
});
