import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { resetHistory } from '../stores/router';
import { unreadReplies } from '../stores/support';
import { renderDom } from '../testing/dom';
import Sidebar from './Sidebar.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));
vi.mock('../services/system', async (original) => ({
  ...(await original<typeof import('../services/system')>()),
  appInfo: vi.fn(async () => ({ channel: 'beta', version: '1.5.0-beta.2' })),
}));

// jsdom lays nothing out: the nav is given a 200px view and an item its place inside the nav's
// scrolled content, the numbers Sidebar reads when the route changes.
function layout(element: HTMLElement, values: Record<string, unknown>) {
  for (const [key, value] of Object.entries(values)) {
    Object.defineProperty(element, key, { value, writable: true, configurable: true });
  }
}

function sidebar() {
  const view = renderDom(Sidebar);
  const nav = view.container.querySelector<HTMLElement>('[data-part="sidebar-nav"]');
  if (!nav) throw new Error('no sidebar nav');
  layout(nav, { clientHeight: 200, scrollTop: 0 });
  const item = (label: string, offsetTop: number) => {
    const button = view.getByRole('button', { name: label });
    layout(button, { offsetParent: nav, offsetTop, offsetHeight: 40 });
    return button;
  };
  return { ...view, nav, item };
}

afterEach(() => {
  resetHistory();
  unreadReplies.set(0);
});

describe('Sidebar logo', () => {
  it('opens the beta report menu without also collapsing the sidebar', async () => {
    const { user, getByRole, findByRole } = sidebar();
    const badge = await findByRole('button', { name: msg('ui.betaBadgeTitle', { version: '1.5.0-beta.2' }) });
    await user.click(badge);
    expect(getByRole('menuitem', { name: msg('ui.betaReport') })).toBeTruthy();
    expect(getByRole('button', { name: msg('ui.collapseSidebar') }).contains(badge)).toBe(false);
  });

  it('switches to icons and back without replacing the focused control or losing the current page', async () => {
    const { user, getByRole, nav } = sidebar();
    const toggle = getByRole('button', { name: msg('ui.collapseSidebar') });
    const friends = getByRole('button', { name: msg('ui.friends') });
    expect(toggle.querySelector('[data-logo-origin]')).not.toBeNull();
    await user.click(friends);
    await user.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(getByRole('button', { name: msg('ui.expandSidebar') })).toBe(toggle);
    expect(nav.closest('aside')?.classList.contains('rail')).toBe(true);
    expect(friends.getAttribute('aria-current')).toBe('page');
    expect(document.activeElement).toBe(toggle);
    await user.keyboard('{Enter}');
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    expect(nav.closest('aside')?.classList.contains('rail')).toBe(false);
    expect(document.activeElement).toBe(toggle);
  });
});

describe('Sidebar plate in a DOM', () => {
  it('scrolls the nav down to an active item below its view', async () => {
    const { user, nav, item } = sidebar();
    const history = item(msg('ui.history'), 400);

    await user.click(history);
    await tick();

    expect(history.getAttribute('aria-current')).toBe('page');
    expect(nav.scrollTop).toBe(240);
  });

  it('scrolls the nav up to an active item above its view', async () => {
    const { user, nav, item } = sidebar();
    nav.scrollTop = 300;
    const catalog = item(msg('ui.allGames'), 48);

    await user.click(catalog);
    await tick();

    expect(nav.scrollTop).toBe(48);
  });

  it('leaves the scroll alone when the active item is already in view', async () => {
    const { user, nav, item } = sidebar();
    nav.scrollTop = 100;
    const friends = item(msg('ui.friends'), 150);

    await user.click(friends);
    await tick();

    expect(nav.scrollTop).toBe(100);
  });
});

describe('Sidebar in a short window: the active item clear of the nav’s fades', () => {
  // Under the short-window step the nav's ends fade over 16px and its scroll-padding-block says so;
  // jsdom applies no container query, so the nav's computed style is given that padding here.
  const FADE = 16;
  let resized: (() => void)[] = [];

  beforeEach(() => {
    resized = [];
    vi.stubGlobal(
      'ResizeObserver',
      class {
        private readonly callback: () => void;
        constructor(callback: () => void) {
          this.callback = callback;
        }
        observe() {
          resized.push(this.callback);
        }
        unobserve() {}
        disconnect() {}
      },
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('signals more items even when the cutoff lands in a separator, only in directions that still scroll', async () => {
    const { nav } = sidebar();
    const hints = () => [...nav.parentElement!.querySelectorAll('.scroll-hint[aria-hidden="true"]')].map((el) => el.getAttribute('data-end'));
    layout(nav, { scrollHeight: 460 });
    for (const notify of resized) notify();
    await tick();
    expect(hints()).toEqual(['bottom']);
    nav.scrollTop = 122;
    nav.dispatchEvent(new Event('scroll'));
    await tick();
    expect(hints()).toEqual(['top', 'bottom']);
    nav.scrollTop = 259.75;
    nav.dispatchEvent(new Event('scroll'));
    await tick();
    expect(hints()).toEqual(['top']);
    layout(nav, { clientHeight: 460, scrollTop: 0 });
    for (const notify of resized) notify();
    await tick();
    expect(hints()).toEqual([]);
  });

  it('defers the focused item’s rail hint until resize delivery has finished', async () => {
    const { container, item } = sidebar();
    const control = item(msg('ui.downloadsNav'), 80);
    control.focus();
    const logo = container.querySelector('.brand')!;
    container.querySelector<HTMLElement>('.wordmark')!.style.display = 'none';

    for (const notify of resized) notify();
    await tick();
    expect(logo.getAttribute('aria-expanded')).toBe('true');
    await new Promise(requestAnimationFrame);
    await tick();
    expect(logo.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(control);
  });

  function short() {
    const view = sidebar();
    const real = window.getComputedStyle.bind(window);
    vi.spyOn(window, 'getComputedStyle').mockImplementation((element, pseudo) => {
      const style = real(element, pseudo);
      if (element !== view.nav) return style;
      return new Proxy(style, {
        get: (target, key) => (key === 'scrollPaddingTop' || key === 'scrollPaddingBottom' ? `${FADE}px` : Reflect.get(target, key, target)),
      });
    });
    return view;
  }

  it('an active item below the view comes up clear of the bottom fade', async () => {
    const { user, nav, item } = short();
    const history = item(msg('ui.history'), 400);

    await user.click(history);
    await tick();

    expect(nav.scrollTop).toBe(400 + 40 + FADE - 200);
  });

  it('an active item above the view comes down clear of the top fade', async () => {
    const { user, nav, item } = short();
    nav.scrollTop = 300;
    const catalog = item(msg('ui.allGames'), 72);

    await user.click(catalog);
    await tick();

    expect(nav.scrollTop).toBe(72 - FADE);
  });

  it('an active item in view but under a fade is brought clear of it', async () => {
    const { user, nav, item } = short();
    nav.scrollTop = 100;
    const friends = item(msg('ui.friends'), 110);

    await user.click(friends);
    await tick();

    expect(nav.scrollTop).toBe(110 - FADE);
  });

  it('an active item already clear of both fades does not move the nav', async () => {
    const { user, nav, item } = short();
    nav.scrollTop = 100;
    const friends = item(msg('ui.friends'), 100 + FADE);

    await user.click(friends);
    await tick();

    expect(nav.scrollTop).toBe(100);
  });

  it('the window getting shorter brings the active item back clear of the bottom fade, and only when it has to', async () => {
    const { user, nav, item } = short();
    const friends = item(msg('ui.friends'), 120);
    await user.click(friends);
    await tick();
    expect(nav.scrollTop).toBe(0);

    layout(nav, { clientHeight: 120 + 40 + FADE });
    for (const callback of resized) callback();
    expect(nav.scrollTop).toBe(0);

    layout(nav, { clientHeight: 150 });
    for (const callback of resized) callback();
    expect(nav.scrollTop).toBe(120 + 40 + FADE - 150);
  });

  it('a nav scrolled by hand stays where it is when the nav grows taller or only changes width, and a shorter one still brings the item back', async () => {
    const { user, nav, item } = short();
    const friends = item(msg('ui.friends'), 120);
    await user.click(friends);
    await tick();
    for (const callback of resized) callback();
    expect(nav.scrollTop).toBe(0);

    nav.scrollTop = 300;
    layout(nav, { clientHeight: 260 });
    for (const callback of resized) callback();
    expect(nav.scrollTop).toBe(300);

    for (const callback of resized) callback();
    expect(nav.scrollTop).toBe(300);

    layout(nav, { clientHeight: 150 });
    for (const callback of resized) callback();
    expect(nav.scrollTop).toBe(120 - FADE);
  });
});

describe('Sidebar counts', () => {
  it('an item with something new says how much as part of its name, and drops it once there is nothing', async () => {
    unreadReplies.set(2);
    const view = renderDom(Sidebar);
    const support = view.getByRole('button', { name: `${msg('tickets.nav')} ${msg('tickets.unreadCount', { count: 2 })}` });
    expect(support.querySelector('[data-part="count-badge"]')?.textContent).toContain('2');

    unreadReplies.set(0);
    await tick();

    expect(view.getByRole('button', { name: msg('tickets.nav') })).toBe(support);
    expect(support.querySelector('[data-part="count-badge"]')).toBeNull();
  });
});
