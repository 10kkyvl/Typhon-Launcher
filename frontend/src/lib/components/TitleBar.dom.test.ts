import { Window } from '@wailsio/runtime';
import { render } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { openLayer } from '../layers';
import type { AppInfo } from '../services/system';
import { initPlatform } from '../stores/window';
import { renderDom, user } from '../testing/dom';
import TitleBar from './TitleBar.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: true }));
let platform = 'windows';
vi.mock('../services/system', () => ({ appInfo: vi.fn(async () => ({ platform }) as AppInfo) }));

const actions = () => ({
  minimise: vi.mocked(Window.Minimise).mock.calls.length,
  toggleMaximise: vi.mocked(Window.ToggleMaximise).mock.calls.length,
  close: vi.mocked(Window.Close).mock.calls.length,
});

function bar() {
  const view = renderDom(TitleBar);
  const caption = view.container.querySelector<HTMLElement>('.titlebar');
  if (!caption) throw new Error('no caption band');
  return {
    ...view,
    caption,
    minimise: view.getByRole('button', { name: msg('ui.minimize') }),
    maximise: view.getByRole('button', { name: msg('ui.maximize') }),
    close: view.getByRole('button', { name: msg('common.close') }),
  };
}

beforeEach(() => {
  vi.clearAllMocks();
});

afterEach(async () => {
  platform = 'windows';
  await initPlatform();
});

describe('TitleBar in a DOM', () => {
  it.each([
    ['minimise', { minimise: 1, toggleMaximise: 0, close: 0 }],
    ['maximise', { minimise: 0, toggleMaximise: 1, close: 0 }],
    ['close', { minimise: 0, toggleMaximise: 0, close: 1 }],
  ] as const)('a click on %s runs that window action once', async (button, expected) => {
    const view = bar();

    await view.user.click(view[button]);

    expect(actions()).toEqual(expected);
  });

  it('on macOS the middle button fills the screen, as the green button does there', async () => {
    platform = 'darwin';
    await initPlatform();
    const view = renderDom(TitleBar);

    await view.user.click(view.getByRole('button', { name: msg('ui.fullscreenEnter') }));

    expect(vi.mocked(Window.ToggleFullscreen)).toHaveBeenCalledTimes(1);
    expect(actions()).toEqual({ minimise: 0, toggleMaximise: 0, close: 0 });
  });

  it('a double-click on the empty caption toggles maximise once', async () => {
    const { user, caption } = bar();

    await user.dblClick(caption);

    expect(actions()).toEqual({ minimise: 0, toggleMaximise: 1, close: 0 });
  });

  it('a double-click on a caption button belongs to the button, not to the caption', async () => {
    const { user, minimise } = bar();

    await user.dblClick(minimise);

    expect(actions()).toEqual({ minimise: 2, toggleMaximise: 0, close: 0 });
  });

  it('keeps the window buttons out of the tab order', async () => {
    const { user, minimise, maximise, close } = bar();

    await user.tab();
    await user.tab();
    await user.tab();

    expect([minimise, maximise, close]).not.toContain(document.activeElement);
    expect(document.activeElement).toBe(document.body);
  });

  it('stays usable while a dialog makes the rest of the app inert, so the window can still be moved and closed', async () => {
    const app = document.createElement('div');
    app.id = 'app';
    const page = document.createElement('main');
    document.body.append(app);
    const view = render(TitleBar, { target: app });
    app.append(page);
    const dialog = document.createElement('div');
    dialog.innerHTML = '<button>OK</button>';
    document.body.append(dialog);
    const close = openLayer(dialog, { dismiss: () => {} });

    const caption = view.container.querySelector('.titlebar') as HTMLElement;
    expect(page.hasAttribute('inert')).toBe(true);
    expect(caption.closest('[inert]')).toBeNull();
    await user().click(view.getByRole('button', { name: msg('common.close') }));
    expect(actions().close).toBe(1);

    close();
    view.unmount();
    app.remove();
    dialog.remove();
  });
});
