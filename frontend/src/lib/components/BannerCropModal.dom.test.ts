import { fireEvent, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { msg } from '../i18n';
import { renderDom } from '../testing/dom';
import { description, hintOnFocus, tabbable } from '../testing/hints';
import BannerCropModal from './BannerCropModal.svelte';

vi.mock('@wailsio/runtime', async () => (await import('../testing/dom')).wailsRuntime());

beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

// jsdom lays nothing out and draws nothing: the stage gets a width, the picture its size, and the
// canvas a context whose encoding never answers, so the save stays running.
function loadedPicture() {
  const stage = screen.getByRole('group', { name: msg('profile.cropTitle') });
  Object.defineProperty(stage, 'clientWidth', { configurable: true, value: 800 });
  const image = stage.querySelector('img') as HTMLImageElement;
  Object.defineProperty(image, 'naturalWidth', { configurable: true, value: 1600 });
  Object.defineProperty(image, 'naturalHeight', { configurable: true, value: 400 });
  return fireEvent.load(image);
}

describe('BannerCropModal while the crop is saved', () => {
  it('holds Cancel and the zoom buttons with a reason, and a press closes nothing', async () => {
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage: () => {} } as unknown as RenderingContext);
    vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(() => {});
    const onsave = vi.fn();
    const { user } = renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave });
    await loadedPicture();

    await user.click(screen.getByRole('button', { name: msg('profile.applyCrop') }));

    const cancel = screen.getByRole('button', { name: msg('common.cancel') });
    const zoom = screen.getByRole('slider', { name: msg('modals.avatarCropZoomLevel') });
    for (const control of [cancel, screen.getByRole('button', { name: msg('modals.avatarCropZoomIn') }), zoom]) {
      expect(tabbable(control)).toBe(true);
      expect(control.getAttribute('aria-disabled')).toBe('true');
      expect(description(control)).toBe(msg('modals.actionRunning'));
    }
    await user.click(cancel);
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(onsave).not.toHaveBeenCalled();
  });
});

describe('BannerCropModal while the picture is not ready', () => {
  const zoomLevel = () => screen.getByRole('slider', { name: msg('modals.avatarCropZoomLevel') }) as HTMLInputElement;

  for (const [state, words] of [
    ['loads', 'profile.cropLoading'],
    ['failed to load', 'profile.cropLoadFailed'],
  ] as const) {
    it(`holds Apply, the zoom and its buttons while the picture ${state}, says so, and neither applies nor zooms`, async () => {
      const onsave = vi.fn();
      const { user } = renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave });
      if (state === 'failed to load') {
        const stage = screen.getByRole('group', { name: msg('profile.cropTitle') });
        await fireEvent.error(stage.querySelector('img') as HTMLImageElement);
      }

      const apply = screen.getByRole('button', { name: msg('profile.applyCrop') });
      const zoom = zoomLevel();
      const zoomButtons = [msg('modals.avatarCropZoomOut'), msg('modals.avatarCropZoomIn')].map((name) => screen.getByRole('button', { name }));
      for (const control of [apply, zoom, ...zoomButtons]) {
        expect(tabbable(control)).toBe(true);
        expect(control.getAttribute('aria-disabled')).toBe('true');
        expect(description(control)).toBe(msg(words));
      }

      await user.click(apply);
      apply.focus();
      await user.keyboard('{Enter}');
      const arrow = new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true });
      zoom.dispatchEvent(arrow);
      zoom.value = '2';
      await fireEvent.input(zoom);
      for (const button of zoomButtons) await user.click(button);

      expect(arrow.defaultPrevented).toBe(true);
      expect(zoom.value).toBe('1');
      expect(onsave).not.toHaveBeenCalled();
      expect(screen.getByRole('dialog')).toBeTruthy();
    });
  }

  it('shows the reason as the hint of Apply and of the zoom on keyboard focus', async () => {
    renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave: vi.fn() });
    expect(await hintOnFocus(zoomLevel())).toBe(msg('profile.cropLoading'));
    expect(await hintOnFocus(screen.getByRole('button', { name: msg('profile.applyCrop') }))).toBe(msg('profile.cropLoading'));
  });

  it('frees Apply and the zoom once the picture is in', async () => {
    renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave: vi.fn() });
    await loadedPicture();
    const apply = screen.getByRole('button', { name: msg('profile.applyCrop') });
    for (const control of [apply, zoomLevel()]) {
      expect(control.hasAttribute('aria-disabled')).toBe(false);
      expect(control.hasAttribute('disabled')).toBe(false);
      expect(description(control)).toBe('');
    }
  });
});

describe('BannerCropModal cancelled', () => {
  it('Cancel while idle closes the dialog and saves nothing', async () => {
    const onsave = vi.fn();
    const { user } = renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave });
    await loadedPicture();

    await user.click(screen.getByRole('button', { name: msg('common.cancel') }));

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(onsave).not.toHaveBeenCalled();
  });
});

describe('BannerCropModal at the ends of the zoom', () => {
  it('holds Zoom out at the least zoom and says why, and zooming in frees it', async () => {
    const { user } = renderDom(BannerCropModal, { open: true, src: 'data:image/png;base64,AA', onsave: vi.fn() });
    await loadedPicture();

    const out = screen.getByRole('button', { name: msg('modals.avatarCropZoomOut') });
    expect(tabbable(out)).toBe(true);
    expect(out.getAttribute('aria-disabled')).toBe('true');
    expect(description(out)).toBe(msg('modals.avatarCropZoomAtMin'));

    await user.click(screen.getByRole('button', { name: msg('modals.avatarCropZoomIn') }));
    expect(out.hasAttribute('aria-disabled')).toBe(false);
  });
});
