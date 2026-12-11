import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { resetHistory } from '../stores/router';
import { unreadReplies } from '../stores/support';
import { renderDom } from '../testing/dom';
import Sidebar from './Sidebar.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());
vi.mock('../services/backend', () => ({ inWails: false }));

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
  // Under the short-window step the nav's ends fade over 24px and its scroll-padding-block says so;
  // jsdom applies no container query, so the nav's computed style is given that padding here.
  const FADE = 24;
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
