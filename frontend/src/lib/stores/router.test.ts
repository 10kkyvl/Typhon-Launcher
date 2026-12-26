import { beforeEach, describe, expect, it } from 'vitest';
import { get } from 'svelte/store';

async function loadRouter() {
  const mod = await import('./router');
  mod.resetHistory();
  return mod;
}

beforeEach(async () => {
  const { resetHistory } = await import('./router');
  resetHistory();
});

describe('router', () => {
  it('starts on the library route', async () => {
    const { route } = await loadRouter();
    expect(get(route).name).toBe('library');
  });

  it('navigates to the profile route with no params', async () => {
    const { navigate, route } = await loadRouter();
    navigate('profile');
    expect(get(route)).toMatchObject({ name: 'profile', params: {} });
  });

  it('keeps profile and settings as separate destinations', async () => {
    const { navigate, route, canGoBack, goBack } = await loadRouter();

    navigate('settings');
    expect(get(route).name).toBe('settings');

    navigate('profile');
    expect(get(route).name).toBe('profile');
    expect(get(canGoBack)).toBe(true);

    goBack();
    expect(get(route).name).toBe('settings');
  });

  it('discards only the forward branch and ignores late teardown from that branch', async () => {
    const { navigate, currentRouteKey, goBack, goForward, canGoForward, stashRoute, recallRoute } = await loadRouter();
    const first = currentRouteKey();
    for (let i = 0; i < 1000; i++) {
      const previous = currentRouteKey();
      navigate(i % 2 ? 'library' : 'installed');
      stashRoute(previous, 'scroll', i + 1);
    }
    const dropped = currentRouteKey();
    goBack();
    const kept = currentRouteKey();
    goForward();
    expect(currentRouteKey()).toBe(dropped);
    goBack();
    navigate('settings');
    expect(get(canGoForward)).toBe(false);
    expect(recallRoute(first, 'scroll')).toBe(1);
    expect(recallRoute(kept, 'scroll')).toBe(1000);
    stashRoute(dropped, 'catalog', { items: ['old'] });
    expect(recallRoute(dropped, 'catalog')).toBeUndefined();
  });

  it('does not recreate a snapshot when the old page unmounts after reset', async () => {
    const { navigate, currentRouteKey, resetHistory, stashRoute, recallRoute } = await loadRouter();
    navigate('catalog');
    const old = currentRouteKey();
    resetHistory();
    stashRoute(old, 'catalog', { items: ['old'] });
    expect(recallRoute(old, 'catalog')).toBeUndefined();
  });

  it('resetHistory drops the stack back to a single library entry', async () => {
    const { navigate, resetHistory, route, canGoBack, canGoForward } = await loadRouter();

    navigate('settings');
    navigate('profile');
    resetHistory();

    expect(get(route)).toMatchObject({ name: 'library', params: {} });
    expect(get(canGoBack)).toBe(false);
    expect(get(canGoForward)).toBe(false);
  });
});

describe('support route', () => {
  it('keeps the ticket, view and topic params and treats each as its own history entry', async () => {
    const { navigate, route, goBack } = await loadRouter();

    navigate('support');
    navigate('support', { view: 'new', topic: 'launcher' });
    expect(get(route)).toMatchObject({ name: 'support', params: { view: 'new', topic: 'launcher' } });

    navigate('support', { ticket: '12' });
    expect(get(route).params).toEqual({ ticket: '12' });

    goBack();
    expect(get(route).params).toEqual({ view: 'new', topic: 'launcher' });
  });
});
